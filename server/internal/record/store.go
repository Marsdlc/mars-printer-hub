// Package record 管理耗材使用记录和打印快照。
package record

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

const (
	StatusSuccess  = 2
	StatusCancel   = 3
	StatusPrinting = 4
)

// 打印途中续料的记录标题。ManualRefill 表示不知道续的是哪一卷，由用户选择。
const (
	AutoRefill   = "自动续料"
	ManualRefill = "手动续料"
)

// Record 是一条耗材使用记录。多色任务用任务 ID 和 AMS 槽位区分。
type Record struct {
	ID               types.ID       `db:"id" json:"id"`
	UserID           types.ID       `db:"user_id" json:"userId"`
	SpoolID          *types.ID      `db:"spool_id" json:"spoolId"`
	TaskID           *types.ID      `db:"task_id" json:"taskId"`
	DeviceID         *string        `db:"device_id" json:"-"`
	AMSRef           *int           `db:"ams_ref" json:"-"`
	Title            *string        `db:"title" json:"title"`
	CoverURL         *string        `db:"cover_url" json:"coverUrl"`
	Status           int            `db:"status" json:"status"`
	PrintProgress    *int           `db:"print_progress" json:"printProgress"`
	TaskWeight       *types.Decimal `db:"task_weight" json:"taskWeight"`
	ActualWeight     *types.Decimal `db:"actual_weight" json:"actualWeight"`
	Cost             *types.Decimal `db:"cost" json:"cost"`
	ElectricityCost  *types.Decimal `db:"electricity_cost" json:"electricityCost"`
	DepreciationCost *types.Decimal `db:"depreciation_cost" json:"depreciationCost"`
	StartTime        *types.Time    `db:"start_time" json:"startTime"`
	EndTime          *types.Time    `db:"end_time" json:"endTime"`
	OrderID          *types.ID      `db:"order_id" json:"orderId"`
	Deleted          bool           `db:"is_delete" json:"-"`
	CreateTime       types.Time     `db:"create_time" json:"createTime"`
	UpdateTime       types.Time     `db:"update_time" json:"-"`
}

// Snapshot 是一个进度点对应的快照。
type Snapshot struct {
	ID         types.ID   `db:"id" json:"id"`
	RecordID   types.ID   `db:"record_id" json:"recordId"`
	Percent    int        `db:"percent" json:"percent"`
	ImageURL   string     `db:"image_url" json:"imageUrl"`
	CreateTime types.Time `db:"create_time" json:"createTime"`
}

const columns = `id, user_id, spool_id, task_id, device_id, ams_ref, title, cover_url, status, print_progress,
task_weight, actual_weight, cost, electricity_cost, depreciation_cost, start_time, end_time, order_id, is_delete, create_time, update_time`

type Store struct{ db *database.DB }

func NewStore(db *database.DB) *Store { return &Store{db: db} }

// FindTask 供后台扣料按全局唯一键查重，已删除的行也占用唯一键。调用方需核对 UserID。
func (s *Store) FindTask(ctx context.Context, q database.Querier, taskID types.ID, amsRef int) (*Record, error) {
	var r Record
	err := q.GetContext(ctx, &r, "SELECT "+columns+" FROM spool_used_records WHERE task_id = ? AND ams_ref = ?", taskID, amsRef)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// Save 保存整条记录，不允许覆盖其他用户或已删除的行。新增时回填主键。
func (s *Store) Save(ctx context.Context, q database.Querier, r *Record) error {
	r.UpdateTime = types.Now()
	args := []any{r.SpoolID, r.TaskID, r.DeviceID, r.AMSRef, r.Title, r.CoverURL, r.Status, r.PrintProgress, r.TaskWeight, r.ActualWeight, r.Cost, r.ElectricityCost, r.DepreciationCost, r.StartTime, r.EndTime, r.OrderID, r.Deleted, r.UpdateTime, r.UserID}
	if r.ID == 0 {
		if r.CreateTime.IsZero() {
			r.CreateTime = r.UpdateTime
		}
		result, err := q.ExecContext(ctx, `INSERT INTO spool_used_records
			(spool_id,task_id,device_id,ams_ref,title,cover_url,status,print_progress,task_weight,actual_weight,cost,
			electricity_cost,depreciation_cost,start_time,end_time,order_id,is_delete,update_time,user_id,create_time)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, append(args, r.CreateTime)...)
		if err != nil {
			return err
		}
		id, err := result.LastInsertId()
		r.ID = types.ID(id)
		return err
	}
	result, err := q.ExecContext(ctx, `UPDATE spool_used_records SET spool_id=?,task_id=?,device_id=?,ams_ref=?,title=?,cover_url=?,
		status=?,print_progress=?,task_weight=?,actual_weight=?,cost=?,electricity_cost=?,depreciation_cost=?,start_time=?,end_time=?,
		order_id=?,is_delete=?,update_time=? WHERE user_id=? AND id=? AND is_delete=0`, append(args, r.ID)...)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return sql.ErrNoRows
	}
	return err
}
