package apikey

import (
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/hms"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type identity struct {
	UserID types.ID `db:"user_id" json:"userId"`
	KeyID  types.ID `db:"id" json:"apiKeyId"`
}

func clientIP(r *http.Request) string {
	first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ",")
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	for _, candidate := range []string{first, r.Header.Get("X-Real-IP"), host} {
		ip := strings.TrimSpace(candidate)
		if net.ParseIP(ip) != nil {
			return ip
		}
	}
	return ""
}

func (s *Service) authenticate(r *http.Request) (identity, error) {
	key := r.Header.Get("X-API-Key")
	if api.Blank(&key) {
		return identity{}, api.Fail(api.CodeNotLogin, "缺少 API Key")
	}
	hash := digest(key)
	var owner identity
	stored := strings.Repeat("0", sha256.Size*2)
	var status int
	var active sql.NullInt64
	ctx := r.Context()
	err := s.db.QueryRowContext(ctx, `SELECT k.id, k.user_id, k.secret_hash, k.status, u.id
 FROM user_api_key k LEFT JOIN user u ON u.id = k.user_id AND u.is_delete = 0 AND (u.is_banned IS NULL OR u.is_banned = 0)
 WHERE k.secret_hash = ?`, hash).Scan(&owner.KeyID, &owner.UserID, &stored, &status, &active)
	switch {
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return identity{}, err
	case subtle.ConstantTimeCompare([]byte(stored), []byte(hash)) != 1 || errors.Is(err, sql.ErrNoRows):
		return identity{}, api.Fail(api.CodeNotLogin, "API Key 无效")
	case status != 1 || !active.Valid:
		return identity{}, api.Fail(api.CodeForbidden, "API Key 不可用")
	}
	// 轮换期间的旧请求不能更新新密钥的使用记录。
	_, err = s.db.ExecContext(ctx, `UPDATE user_api_key SET last_used_time = ?, last_used_ip = ?
 WHERE id = ? AND user_id = ? AND status = 1 AND secret_hash = ?`, types.Now(), clientIP(r), owner.KeyID, owner.UserID, hash)
	return owner, err
}

// Bucket4j 的 GREEDY 模式：每个用户最多积累 60 次，每秒恢复一次。
// 记录桶重新填满的时刻，可保留不足一秒的进度。只有有效密钥才会创建记录。
type limiter struct {
	mu    sync.Mutex
	full  map[types.ID]time.Time
	sweep time.Time
}

func (l *limiter) allow(id types.ID, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.full == nil {
		l.full = make(map[types.ID]time.Time)
	}
	if !now.Before(l.sweep) {
		for user, full := range l.full {
			if !full.After(now) {
				delete(l.full, user)
			}
		}
		l.sweep = now.Add(time.Minute)
	}
	full := l.full[id]
	if full.Before(now) {
		full = now
	}
	if full.Sub(now) > 59*time.Second {
		return false
	}
	l.full[id] = full.Add(time.Second)
	return true
}

func (s *Service) registerOpen(router *api.Router) {
	router.Public("GET /api/open/ping", func(http.ResponseWriter, *http.Request) (any, error) { return "pong", nil })
	router.Public("GET /api/open/whoami", func(_ http.ResponseWriter, r *http.Request) (any, error) { return s.authenticate(r) })
	router.Public("GET /api/open/device/{deviceId}", s.device)
}

type deviceView struct {
	Name          string            `json:"name"`
	DeviceID      string            `json:"deviceId"`
	Model         *string           `json:"model"`
	PrintStatus   bambu.Opt[string] `json:"printStatus"`
	PrintProgress bambu.Opt[int]    `json:"printProgress"`
	TaskImage     *string           `json:"taskImage"`
	RemainingTime bambu.Opt[int]    `json:"remainingTime"`
	ChamberLight  bambu.Opt[string] `json:"chamberLight"`
	ChamberLight2 bambu.Opt[string] `json:"chamberLight2"`
	WorkLight     bambu.Opt[string] `json:"workLight"`
	Fans          *bambu.Fans       `json:"fans"`
	BedTemp       *int              `json:"bedTemp"`
	ChamberTemp   *int              `json:"chamberTemp"`
	bambu.Nozzles
	LayerNum      bambu.Opt[int]    `json:"layerNum"`
	TotalLayerNum bambu.Opt[int]    `json:"totalLayerNum"`
	TrayType      bambu.Opt[string] `json:"trayType"`
	HMSErrors     []hms.Error       `json:"hmsErrors"`
}

func (s *Service) device(_ http.ResponseWriter, r *http.Request) (any, error) {
	owner, err := s.authenticate(r)
	if err != nil {
		return nil, err
	}
	if !s.limit.allow(owner.UserID, time.Now()) {
		return nil, api.ErrTooMany
	}
	id := r.PathValue("deviceId")
	if api.Blank(&id) {
		return nil, api.Fail(api.CodeParams, "设备 ID 不能为空")
	}
	p, err := s.printers.ByDeviceID(r.Context(), id)
	if err != nil {
		return nil, err
	}
	if p == nil || p.DeviceID != id || p.UserID != owner.UserID {
		return nil, api.Fail(api.CodeNoAuth, "无权访问该设备")
	}
	v := deviceView{Name: p.Name, DeviceID: id, Model: p.ModelName()}
	status := s.status(id)
	if status == nil {
		return v, nil
	}
	if reported := status.ReportedModel(); bambu.FindModel(p.ModelCode()) == nil && reported != nil {
		v.Model = &reported.Name
	}
	// Java 在任务结束后仍保留封面。用最新任务记录恢复，不能带出原机主的封面。
	err = s.db.QueryRowContext(r.Context(), `SELECT cover_url FROM spool_used_records
  WHERE user_id = ? AND device_id = ? AND is_delete = 0 ORDER BY start_time DESC, id DESC LIMIT 1`,
		owner.UserID, id).Scan(&v.TaskImage)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	v.PrintStatus, v.PrintProgress, v.RemainingTime = status.GcodeState, status.McPercent, status.McRemainingTime
	v.ChamberLight, v.ChamberLight2, v.WorkLight = status.Light("chamber_light"), status.Light("chamber_light2"), status.Light("work_light")
	v.Fans, v.BedTemp, v.ChamberTemp = new(status.Fans()), &status.BedTemper.V, new(status.ChamberTemp())
	v.LayerNum, v.TotalLayerNum = status.LayerNum, status.TotalLayerNum
	v.Nozzles = status.Nozzles(status.UsesToolRack(p.ModelCode(), id))
	v.HMSErrors = hms.Resolve(status.HMS, p.ModelCode())
	if slot, ok := status.ActiveSlot(); ok {
		if tray := status.Tray(slot); tray != nil {
			v.TrayType = tray.Type
		}
	}
	return v, nil
}
