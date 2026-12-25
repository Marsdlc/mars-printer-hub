package spool

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jmoiron/sqlx"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type Store struct{ db *database.DB }

func NewStore(db *database.DB) *Store { return &Store{db} }

// ManualUse 在同一事务中保存手动使用记录。
type ManualUse func(context.Context, database.Querier, types.ID, types.ID, *types.Decimal, types.Time) error

func (s *Store) Register(router *api.Router, manual ManualUse, scale api.Handler) {
	router.Handle("POST /api/spool/add", s.add)
	router.Handle("PUT /api/spool/update", s.update)
	router.Handle("GET /api/spool/{id}", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := api.SpringPathID(r, "id")
		if err != nil {
			return nil, err
		}
		return Owned(r.Context(), s.db, id, "无权限查看此耗材", "")
	})
	router.Handle("DELETE /api/spool/delete/{id}", s.remove)
	router.Handle("POST /api/spool/use", s.weight(manual))
	router.Handle("POST /api/spool/calibrate", s.weight(nil))
	router.Handle("GET /api/spool/calibrate/weight", scale)
	router.Handle("GET /api/spool/options", s.options)
	router.Handle("GET /api/spool/list/page", s.page)
	for _, name := range []string{"all", "available", "available/with-id", "latest5", "bound"} {
		router.Handle("GET /api/spool/list/"+name, s.list(name))
	}
	router.Handle("GET /api/spool/summary", s.summary)
}

// Owned 查询当前用户的耗材。修改重量前由调用方在事务内加锁。
func Owned(ctx context.Context, q database.Querier, id types.ID, denied, lock string) (*Spool, error) {
	var v Spool
	err := q.GetContext(ctx, &v, "SELECT "+columns+" FROM spools WHERE id=? AND is_delete=0"+lock, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, api.Fail(api.CodeNotFound, "耗材不存在")
	}
	if err != nil {
		return nil, err
	}
	if v.UserID != api.UserID(ctx) {
		return nil, api.Fail(api.CodeNoAuth, denied)
	}
	v.computeRemaining()
	return &v, nil
}

type fields struct {
	Name         *string        `json:"name"`
	MaterialType *string        `json:"materialType"`
	Color        *string        `json:"color"`
	Brand        *string        `json:"brand"`
	NetWeight    *types.Decimal `json:"netWeight"`
	SpoolWeight  *types.Decimal `json:"spoolWeight"`
	UsedWeight   *types.Decimal `json:"usedWeight"`
	Price        *types.Decimal `json:"price"`
	Appearance   *int           `json:"appearance"`
	Remark       *string        `json:"remark"`
}

func (f *fields) validate() error {
	if f.NetWeight != nil && !f.NetWeight.IsPositive() {
		return api.Fail(api.CodeParams, "净重必须大于0")
	}
	if f.SpoolWeight != nil && !f.SpoolWeight.IsPositive() {
		return api.Fail(api.CodeParams, "料盘重量必须大于0")
	}
	if !api.Blank(f.Color) {
		*f.Color = strings.ToUpper(*f.Color)
	}
	return nil
}

type createRequest struct {
	fields
	Num json.RawMessage `json:"num"`
}

func (s *Store) add(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := api.Bind[createRequest](w, r)
	if err != nil {
		return nil, err
	}
	if err := api.Check(api.NotBlank(d.Name, "耗材名称不能为空"), api.NotBlank(d.MaterialType, "材料类型不能为空"), api.NotNil(d.NetWeight, "净重不能为空"), api.NotNil(d.SpoolWeight, "料盘重量不能为空"), d.validate()); err != nil {
		return nil, err
	}
	count := new(1)
	if d.Num != nil {
		if err := json.Unmarshal(d.Num, &count); err != nil {
			return nil, api.Fail(api.CodeSystem, "系统错误")
		}
	}
	if count == nil {
		return nil, api.Fail(api.CodeParams, "数量不能为空")
	}
	if *count < 1 {
		return nil, api.Fail(api.CodeParams, "数量不能小于1")
	}
	if *count > 10 {
		return nil, api.Fail(api.CodeParams, "数量不能大于10")
	}
	if d.Appearance == nil {
		d.Appearance = new(1)
	}
	if d.UsedWeight == nil {
		d.UsedWeight = new(types.Decimal)
	}
	ctx := r.Context()
	v := Spool{UserID: api.UserID(ctx), Name: *d.Name, MaterialType: d.MaterialType, Brand: d.Brand, Color: d.Color, NetWeight: d.NetWeight, SpoolWeight: d.SpoolWeight, UsedWeight: d.UsedWeight, Appearance: d.Appearance, Remark: d.Remark, Price: d.Price}
	v.computeRemaining()
	err = s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		for range *count {
			now := types.Now()
			if _, err := tx.ExecContext(ctx, `INSERT INTO spools(user_id,name,material_type,color,brand,net_weight,spool_weight,used_weight,price,appearance,remark,create_time,update_time)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, v.UserID, v.Name, v.MaterialType, v.Color, v.Brand, v.NetWeight, v.SpoolWeight, v.UsedWeight, v.Price, v.Appearance, v.Remark, now, now); err != nil {
				return err
			}
		}
		return nil
	})
	// Java 返回批量复制前的模板，没有某一卷的主键和审计时间。
	return struct {
		Spool
		ID         *types.ID   `json:"id"`
		CreateTime *types.Time `json:"createTime"`
		UpdateTime *types.Time `json:"updateTime"`
	}{Spool: v}, err
}

type updateRequest struct {
	fields
	ID            *types.ID   `json:"id"`
	FirstUsedTime *types.Time `json:"firstUsedTime"`
	LastUsedTime  *types.Time `json:"lastUsedTime"`
}

func (s *Store) update(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := api.Bind[updateRequest](w, r)
	if err != nil {
		return nil, err
	}
	if err := api.Check(api.NotNil(d.ID, "耗材ID不能为空"), d.validate()); err != nil {
		return nil, err
	}
	ctx := r.Context()
	var updated *Spool
	err = s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		if _, err := Owned(ctx, tx, *d.ID, "无权操作此耗材", s.db.ForUpdate()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE spools SET name=COALESCE(?,name),material_type=COALESCE(?,material_type),color=COALESCE(?,color),
			brand=COALESCE(?,brand),net_weight=COALESCE(?,net_weight),spool_weight=COALESCE(?,spool_weight),used_weight=COALESCE(?,used_weight),
			price=COALESCE(?,price),appearance=COALESCE(?,appearance),remark=COALESCE(?,remark),first_used_time=COALESCE(?,first_used_time),
			last_used_time=COALESCE(?,last_used_time),update_time=? WHERE id=? AND user_id=? AND is_delete=0`, d.Name, d.MaterialType, d.Color, d.Brand, d.NetWeight, d.SpoolWeight, d.UsedWeight, d.Price, d.Appearance, d.Remark, d.FirstUsedTime, d.LastUsedTime, types.Now(), d.ID, api.UserID(ctx))
		if err != nil {
			return err
		}
		updated, err = Owned(ctx, tx, *d.ID, "无权操作此耗材", "")
		return err
	})
	return updated, err
}

func (s *Store) remove(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := api.SpringPathID(r, "id")
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	return true, s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		if _, err := Owned(ctx, tx, id, "无权限操作此耗材", s.db.ForUpdate()); err != nil {
			return err
		}
		now := types.Now()
		for _, query := range []string{
			"UPDATE spools SET is_delete=1,update_time=? WHERE id=? AND user_id=? AND is_delete=0",
			"UPDATE spool_used_records SET is_delete=1,update_time=? WHERE spool_id=? AND user_id=? AND is_delete=0",
			"UPDATE ams_slots SET spool_id=NULL,update_time=? WHERE spool_id=? AND user_id=?",
		} {
			if _, err := tx.ExecContext(ctx, query, now, id, api.UserID(ctx)); err != nil {
				return err
			}
		}
		return nil
	})
}

type weightRequest struct {
	SpoolID    *types.ID      `json:"spoolId"`
	UsedWeight *types.Decimal `json:"usedWeight"`
}

func (s *Store) weight(manual ManualUse) api.Handler {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		d, err := api.Bind[weightRequest](w, r)
		if err != nil {
			return nil, err
		}
		if err := api.Check(api.NotNil(d.SpoolID, "耗材ID不能为空"), api.NotNil(d.UsedWeight, "使用重量不能为空")); err != nil {
			return nil, err
		}
		if !d.UsedWeight.IsPositive() {
			return nil, api.Fail(api.CodeParams, "使用重量必须大于0")
		}
		ctx := r.Context()
		var updated *Spool
		err = s.db.InTx(ctx, func(tx *sqlx.Tx) error {
			v, err := Owned(ctx, tx, *d.SpoolID, "无权操作此耗材", s.db.ForUpdate())
			if err != nil {
				return err
			}
			weight := *d.UsedWeight
			if manual != nil {
				weight.Decimal = weight.Add(v.Used())
			}
			if v.NetWeight != nil && weight.GreaterThan(v.NetWeight.Decimal) {
				return api.Fail(api.CodeParams, "使用重量超过耗材净重")
			}
			now := types.Now()
			if manual == nil {
				// 校准提交的是绝对重量。
				if _, err := tx.ExecContext(ctx, `UPDATE spools SET used_weight=?,first_used_time=COALESCE(first_used_time,?),last_used_time=?,update_time=?
					WHERE id=? AND user_id=? AND is_delete=0`, weight, now, now, now, v.ID, v.UserID); err != nil {
					return err
				}
			} else {
				if err := v.AdjustWeight(ctx, tx, d.UsedWeight.Decimal, now, true); err != nil {
					return err
				}
				if err := manual(ctx, tx, v.UserID, v.ID, d.UsedWeight, now); err != nil {
					return err
				}
			}
			if v.FirstUsedTime == nil {
				v.FirstUsedTime = &now
			}
			v.LastUsedTime, v.UpdateTime, v.UsedWeight = &now, now, &weight
			v.computeRemaining()
			updated = v
			return nil
		})
		return updated, err
	}
}
