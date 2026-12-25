// Package printer 保存打印机、AMS 和槽位绑定。
package printer

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/jmoiron/sqlx"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// Printer 是一台打印机。
type Printer struct {
	ID       types.ID `db:"id"`
	UserID   types.ID `db:"user_id"`
	Name     string   `db:"name"`
	DeviceID string   `db:"device_id"`
	// Model 是型号代码，例如 C12。
	Model *string `db:"model"`
	// AccessCode 相当于打印机密码，不能写进日志。
	AccessCode          *string    `db:"access_code"`
	IPAddress           *string    `db:"ip_address"`
	Location            *string    `db:"location"`
	PowerEntityID       *string    `db:"power_entity_id"`
	ChamberTempEntityID *string    `db:"chamber_temp_entity_id"`
	CustomCameraRTSPURL *string    `db:"custom_camera_rtsp_url"`
	Sort                *int       `db:"sort"`
	CreateTime          types.Time `db:"create_time"`
	UpdateTime          types.Time `db:"update_time"`
}

const columns = `id, user_id, name, device_id, model, access_code, ip_address, location, power_entity_id, chamber_temp_entity_id,
	custom_camera_rtsp_url, sort, create_time, update_time`

// String 避免访问码随日志输出。
func (p Printer) String() string { return "Printer(" + p.DeviceID + ")" }

// GoString 与 String 相同，覆盖 %#v。
func (p Printer) GoString() string { return p.String() }

// ModelCode 返回型号代码，没有时为空。
func (p *Printer) ModelCode() string {
	if p.Model == nil {
		return ""
	}
	return *p.Model
}

// ModelName 返回显示用的型号，未知型号原样返回。
func (p *Printer) ModelName() *string {
	if model := bambu.FindModel(p.ModelCode()); model != nil {
		return &model.Name
	}
	return p.Model
}

// AMS 是数据库中的一个 AMS。
type AMS struct {
	ID                  types.ID `db:"id"`
	PrinterID           types.ID `db:"printer_id"`
	UserID              types.ID `db:"user_id"`
	No                  int      `db:"ams_no"`
	TemperatureEntityID *string  `db:"temperature_entity_id"`
	HumidityEntityID    *string  `db:"humidity_entity_id"`
	Slots               []*Slot  `db:"-"`
}

// Slot 是 AMS 的一个槽位，SpoolID 为空表示没有绑定耗材。
type Slot struct {
	ID      types.ID  `db:"id"`
	AMSID   types.ID  `db:"ams_id"`
	No      int       `db:"slot_no"`
	SpoolID *types.ID `db:"spool_id"`
}

// Slot 按编号查找槽位，不存在时返回 nil。
func (a *AMS) Slot(no int) *Slot {
	for _, slot := range a.Slots {
		if slot.No == no {
			return slot
		}
	}
	return nil
}

const amsColumns = "id, printer_id, user_id, ams_no, temperature_entity_id, humidity_entity_id"

// Store 读写打印机。
type Store struct{ db *database.DB }

func NewStore(db *database.DB) *Store { return &Store{db} }

func getOne[T any](ctx context.Context, db database.Querier, query string, args ...any) (*T, error) {
	var value T
	err := db.GetContext(ctx, &value, query, args...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &value, nil
}

// ByDeviceID 按设备 ID 查询，不存在时返回 nil。
func (s *Store) ByDeviceID(ctx context.Context, deviceID string) (*Printer, error) {
	return getOne[Printer](ctx, s.db, "SELECT "+columns+" FROM printers WHERE device_id = ?", deviceID)
}

// ByUser 返回用户的所有打印机。
func (s *Store) ByUser(ctx context.Context, userID types.ID) ([]*Printer, error) {
	printers := []*Printer{}
	err := s.db.SelectContext(ctx, &printers, "SELECT "+columns+" FROM printers WHERE user_id = ? ORDER BY sort, id", userID)
	return printers, err
}

var errMissing = api.Fail(api.CodeNotFound, "打印机不存在")

// Owned 返回当前用户的打印机，不存在或属于其他用户时返回错误。
func (s *Store) Owned(ctx context.Context, id types.ID) (*Printer, error) {
	printer, err := getOne[Printer](ctx, s.db, "SELECT "+columns+" FROM printers WHERE id = ?", id)
	return own(ctx, printer, err, "无权限")
}

// OwnedDevice 与 Owned 相同，按设备 ID 查询。
func (s *Store) OwnedDevice(ctx context.Context, deviceID string) (*Printer, error) {
	printer, err := s.ByDeviceID(ctx, deviceID)
	return own(ctx, printer, err, "无权操作该打印机")
}

func own(ctx context.Context, printer *Printer, err error, denied string) (*Printer, error) {
	switch {
	case err != nil:
		return nil, err
	case printer == nil:
		return nil, errMissing
	case printer.UserID != api.UserID(ctx):
		return nil, api.Fail(api.CodeNoAuth, denied)
	}
	return printer, nil
}

// AMSList 返回打印机的所有 AMS 和槽位。
func (s *Store) AMSList(ctx context.Context, printerID types.ID) ([]*AMS, error) {
	var units []*AMS
	if err := s.db.SelectContext(ctx, &units, "SELECT "+amsColumns+" FROM ams WHERE printer_id = ? ORDER BY ams_no", printerID); err != nil {
		return nil, err
	}
	var slots []*Slot
	if err := s.db.SelectContext(ctx, &slots, `SELECT s.id, s.ams_id, s.slot_no, s.spool_id FROM ams_slots s JOIN ams a ON a.id = s.ams_id
		WHERE a.printer_id = ? ORDER BY s.slot_no`, printerID); err != nil {
		return nil, err
	}
	for _, slot := range slots {
		if i := slices.IndexFunc(units, func(a *AMS) bool { return a.ID == slot.AMSID }); i >= 0 {
			units[i].Slots = append(units[i].Slots, slot)
		}
	}
	return units, nil
}

// OwnedAMS 返回当前用户的 AMS。
func (s *Store) OwnedAMS(ctx context.Context, id types.ID, denied string) (*AMS, error) {
	ams, err := getOne[AMS](ctx, s.db, "SELECT "+amsColumns+" FROM ams WHERE id = ?", id)
	switch {
	case err != nil:
		return nil, err
	case ams == nil:
		return nil, api.Fail(api.CodeNotFound, "AMS 不存在")
	case ams.UserID != api.UserID(ctx):
		return nil, api.Fail(api.CodeNoAuth, denied)
	}
	err = s.db.SelectContext(ctx, &ams.Slots, "SELECT id, ams_id, slot_no, spool_id FROM ams_slots WHERE ams_id = ? ORDER BY slot_no", id)
	return ams, err
}

// SetEntities 保存 AMS 的 Home Assistant 温湿度实体，空白表示取消。
func (s *Store) SetEntities(ctx context.Context, amsID types.ID, temperature, humidity *string) error {
	optional := func(value *string) *string {
		if api.Blank(value) {
			return nil
		}
		return value
	}
	_, err := s.db.ExecContext(ctx, "UPDATE ams SET temperature_entity_id = ?, humidity_entity_id = ? WHERE id = ?",
		optional(temperature), optional(humidity), amsID)
	return err
}

// Bind 把耗材放进槽位，耗材原来所在的槽位会清空。spoolID 为 0 表示清空槽位。
func (s *Store) Bind(ctx context.Context, userID, amsID types.ID, slotNo int, spoolID types.ID) error {
	return s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		now := types.Now()
		var value *types.ID
		if spoolID != 0 {
			value = &spoolID
			// 先锁定这一卷，否则同时绑定到两个槽位时都会成功
			var id types.ID
			if err := tx.GetContext(ctx, &id, "SELECT id FROM spools WHERE id = ? AND user_id = ? AND is_delete = 0"+s.db.ForUpdate(), spoolID, userID); errors.Is(err, sql.ErrNoRows) {
				return api.Fail(api.CodeNotFound, "耗材不存在")
			} else if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE ams_slots SET spool_id = NULL, update_time = ? WHERE spool_id = ? AND user_id = ?", now, spoolID, userID); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, "UPDATE ams_slots SET spool_id = ?, update_time = ? WHERE ams_id = ? AND slot_no = ?", value, now, amsID, slotNo)
		return err
	})
}

// SyncLayout 为识别出的料架和它的外挂料盘补建槽位记录，已有的不变。普通 AMS 由“同步打印机”创建。
func (s *Store) SyncLayout(ctx context.Context, printer *Printer, status *bambu.Status) error {
	return s.addSlots(ctx, printer, rackLayout(printer, status))
}

// SyncAll 为打印机上报的所有 AMS 和外挂料盘补建槽位记录，已有的不变。
func (s *Store) SyncAll(ctx context.Context, printer *Printer, status *bambu.Status) error {
	layout := rackLayout(printer, status)
	add := func(amsNo int, trays ...*bambu.Tray) {
		layout[amsNo] = slices.Clip(layout[amsNo]) // 没有槽位时也要建 AMS
		for _, tray := range trays {
			if tray.ID.OK {
				layout[amsNo] = append(layout[amsNo], tray.No())
			}
		}
	}
	for _, unit := range status.Units() {
		if status.Rack(unit) == nil {
			add(unit.No(), status.Trays(unit)...)
		}
	}
	if status.VtTray != nil {
		add(bambu.TrayExternal, status.VtTray)
	}
	for _, tray := range status.External(status.UsesToolRack(printer.ModelCode(), printer.DeviceID)) {
		add(tray.No(), tray)
	}
	return s.addSlots(ctx, printer, layout)
}

func rackLayout(printer *Printer, status *bambu.Status) map[int][]int {
	layout := map[int][]int{}
	for _, unit := range status.Units() {
		if rack := status.Rack(unit); rack != nil {
			for slot := range rack.Slots {
				layout[unit.No()] = append(layout[unit.No()], slot)
			}
		}
	}
	if status.UsesToolRack(printer.ModelCode(), printer.DeviceID) {
		// 外挂料盘为空时不显示，提前建好记录，装料后就能直接绑定
		for _, id := range status.ExternalIDs() {
			layout[id] = []int{id}
		}
	}
	return layout
}

// addSlots 补建缺少的 AMS 和槽位，键是 AMS 编号，值是槽位编号。
func (s *Store) addSlots(ctx context.Context, printer *Printer, layout map[int][]int) error {
	if len(layout) == 0 {
		return nil
	}
	ignoreDuplicate := " ON CONFLICT DO NOTHING"
	if s.db.Type == config.MySQL {
		ignoreDuplicate = " ON DUPLICATE KEY UPDATE id = id"
	}
	return s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		for _, amsNo := range slices.Sorted(maps.Keys(layout)) {
			if _, err := tx.ExecContext(ctx, "INSERT INTO ams (printer_id, user_id, ams_no) VALUES (?, ?, ?)"+ignoreDuplicate,
				printer.ID, printer.UserID, amsNo); err != nil {
				return err
			}
			ams, err := getOne[AMS](ctx, tx, "SELECT "+amsColumns+" FROM ams WHERE printer_id = ? AND ams_no = ?", printer.ID, amsNo)
			if err != nil {
				return err
			}
			if ams == nil || ams.UserID != printer.UserID {
				continue
			}
			slots := slices.Compact(slices.Sorted(slices.Values(layout[amsNo])))
			if len(slots) == 0 {
				continue
			}
			args := make([]any, 0, len(slots)*3)
			for _, slot := range slots {
				args = append(args, ams.ID, ams.UserID, slot)
			}
			query := "INSERT INTO ams_slots (ams_id, user_id, slot_no) VALUES " + strings.TrimSuffix(strings.Repeat("(?, ?, ?), ", len(slots)), ", ")
			if _, err := tx.ExecContext(ctx, query+ignoreDuplicate, args...); err != nil {
				return err
			}
		}
		return nil
	})
}

// Synced 是从拓竹云和打印机得到的最新信息。IPAddress 为空表示未知，保留原值。
type Synced struct {
	DeviceID   string
	Name       string
	Model      func(previous string) *string
	AccessCode *string
	IPAddress  string
}

// Save 按设备 ID 新建或更新打印机。设备换了所属用户时，原用户的槽位绑定会清除。
func (s *Store) Save(ctx context.Context, userID types.ID, d Synced) (*Printer, error) {
	err := s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		existing, err := getOne[Printer](ctx, tx, "SELECT "+columns+" FROM printers WHERE device_id = ?", d.DeviceID)
		if err != nil {
			return err
		}
		var ip *string
		if d.IPAddress != "" {
			ip = &d.IPAddress
		}
		if existing == nil {
			_, err := tx.ExecContext(ctx, "INSERT INTO printers (user_id, name, device_id, model, access_code, ip_address) VALUES (?, ?, ?, ?, ?, ?)",
				userID, d.Name, d.DeviceID, d.Model(""), d.AccessCode, ip)
			return err
		}
		if existing.UserID != userID {
			if err := deleteAMS(ctx, tx, existing.ID); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE printers SET user_id = ?, name = ?, model = COALESCE(?, model), access_code = COALESCE(?, access_code),
			ip_address = COALESCE(?, ip_address), update_time = ? WHERE id = ?`, userID, cmp.Or(d.Name, existing.Name), d.Model(existing.ModelCode()), d.AccessCode, ip, types.Now(), existing.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.ByDeviceID(ctx, d.DeviceID)
}

// SetConnection 更新局域网连接信息。空值保留原值。
func (s *Store) SetConnection(ctx context.Context, id types.ID, accessCode *string, ip string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE printers SET access_code = COALESCE(?, access_code), ip_address = COALESCE(NULLIF(?, ''), ip_address), update_time = ? WHERE id = ?",
		accessCode, ip, types.Now(), id)
	return err
}

func deleteAMS(ctx context.Context, tx *sqlx.Tx, printerID types.ID) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM ams_slots WHERE ams_id IN (SELECT id FROM ams WHERE printer_id = ?)", printerID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM ams WHERE printer_id = ?", printerID)
	return err
}

// Delete 删除打印机及其 AMS 和槽位。耗材和使用记录保留。
func (s *Store) Delete(ctx context.Context, id types.ID) error {
	return s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		if err := deleteAMS(ctx, tx, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM printers WHERE id = ?", id)
		return err
	})
}
