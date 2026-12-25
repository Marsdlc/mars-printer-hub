// Package cloud 访问拓竹云：登录、设备列表和打印任务。
package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
	"github.com/Marsdlc/mars-printer-hub/server/internal/user"
)

const (
	chinaURL        = "https://api.bambulab.cn"
	otherURL        = "https://api.bambulab.com"
	userAgent       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36"
	requestTimeout  = 15 * time.Second
	maxResponseSize = 16 << 20
)

// Client 调用拓竹云接口。
type Client struct {
	http *http.Client
	// baseURL 为空时按用户的区域选择，只有测试需要设置。
	baseURL string
}

func NewClient(baseURL string) *Client {
	return &Client{&http.Client{Timeout: requestTimeout}, baseURL}
}

// Device 是拓竹账号下的一台打印机。
type Device struct {
	ID          bambu.Opt[string] `json:"dev_id"`
	Name        bambu.Opt[string] `json:"name"`
	Online      bambu.Opt[bool]   `json:"online"`
	PrintStatus bambu.Opt[string] `json:"print_status"`
	// ModelName 是型号代码，ProductName 是商品名。
	ModelName   bambu.Opt[string] `json:"dev_model_name"`
	ProductName bambu.Opt[string] `json:"dev_product_name"`
	// AccessCode 相当于打印机密码，不能写进日志。
	AccessCode     bambu.Opt[string]  `json:"dev_access_code"`
	NozzleDiameter bambu.Opt[float64] `json:"nozzle_diameter"`
	Structure      bambu.Opt[string]  `json:"dev_structure"`
}

// 任务状态。
const (
	TaskSuccess  = 2
	TaskCanceled = 3
	TaskPrinting = 4
)

// Task 是一次打印任务。
type Task struct {
	ID               bambu.Opt[types.ID] `json:"id"`
	DesignID         bambu.Opt[types.ID] `json:"designId"`
	DesignTitle      bambu.Opt[string]   `json:"designTitle"`
	InstanceID       bambu.Opt[types.ID] `json:"instanceId"`
	ModelID          bambu.Opt[string]   `json:"modelId"`
	Title            bambu.Opt[string]   `json:"title"`
	Cover            bambu.Opt[string]   `json:"cover"`
	Status           bambu.Opt[int]      `json:"status"`
	FeedbackStatus   bambu.Opt[int]      `json:"feedbackStatus"`
	StartTime        bambu.Opt[string]   `json:"startTime"`
	EndTime          bambu.Opt[string]   `json:"endTime"`
	Weight           bambu.Opt[float64]  `json:"weight"`
	Length           bambu.Opt[int]      `json:"length"`
	CostTime         bambu.Opt[int]      `json:"costTime"`
	ProfileID        bambu.Opt[types.ID] `json:"profileId"`
	PlateIndex       bambu.Opt[int]      `json:"plateIndex"`
	PlateName        bambu.Opt[string]   `json:"plateName"`
	DeviceID         bambu.Opt[string]   `json:"deviceId"`
	AMSDetailMapping []Filament          `json:"amsDetailMapping"`
	Mode             bambu.Opt[string]   `json:"mode"`
	IsPublicProfile  bambu.Opt[bool]     `json:"isPublicProfile"`
	IsPrintable      bambu.Opt[bool]     `json:"isPrintable"`
	DeviceModel      bambu.Opt[string]   `json:"deviceModel"`
	DeviceName       bambu.Opt[string]   `json:"deviceName"`
	BedType          bambu.Opt[string]   `json:"bedType"`
}

// Filament 是任务中一种耗材的用量，AMS 是槽位编号，见 bambu.Status.TaskSlot。
type Filament struct {
	AMS                bambu.Opt[int]     `json:"ams"`
	SourceColor        bambu.Opt[string]  `json:"sourceColor"`
	TargetColor        bambu.Opt[string]  `json:"targetColor"`
	FilamentID         bambu.Opt[string]  `json:"filamentId"`
	FilamentType       bambu.Opt[string]  `json:"filamentType"`
	TargetFilamentType bambu.Opt[string]  `json:"targetFilamentType"`
	Weight             bambu.Opt[float64] `json:"weight"`
}

// DisplayTitle 优先使用模型名称。
func (t *Task) DisplayTitle() string {
	if strings.TrimSpace(t.DesignTitle.V) != "" {
		return t.DesignTitle.V
	}
	return t.Title.V
}

// Started 返回开始时间，无法识别时为零值。
func (t *Task) Started() time.Time {
	start, _ := time.Parse(time.RFC3339, t.StartTime.V)
	return start
}

// Ended 返回任务是否已结束，以及结束时间。时间无法识别时为零值。
func (t *Task) Ended() (bool, time.Time) {
	if t.Status.V != TaskSuccess && t.Status.V != TaskCanceled {
		return false, time.Time{}
	}
	end, _ := time.Parse(time.RFC3339, t.EndTime.V)
	return true, end
}

// TaskList 是任务列表。
type TaskList struct {
	Total bambu.Opt[int] `json:"total"`
	Hits  []*Task        `json:"hits"`
}

type loginResponse struct {
	Error       bambu.Opt[string] `json:"error"`
	AccessToken bambu.Opt[string] `json:"accessToken"`
	ExpiresIn   bambu.Opt[int64]  `json:"expiresIn"`
	LoginType   bambu.Opt[string] `json:"loginType"`
}

// StatusError 是拓竹云返回的 HTTP 错误。
type StatusError int

func (e StatusError) Error() string { return "拓竹云返回 HTTP " + strconv.Itoa(int(e)) }

var errNoToken = errors.New("没有拓竹云令牌")

func (c *Client) do(ctx context.Context, region user.Region, method, path, token string, body, result any) error {
	base := c.baseURL
	switch {
	case base != "":
	case region == user.Other:
		base = otherURL
	default:
		base = chinaURL
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, base+path, reader)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", userAgent)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= 400 {
		return StatusError(response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponseSize))
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := jsonv2.Unmarshal(data, result); err != nil {
		return fmt.Errorf("拓竹云响应无法解析：%w", err)
	}
	return nil
}

func (c *Client) login(ctx context.Context, region user.Region, body map[string]string) (loginResponse, error) {
	var response loginResponse
	err := c.do(ctx, region, http.MethodPost, "/v1/user-service/user/login", "", body, &response)
	return response, err
}

func (c *Client) sendCode(ctx context.Context, region user.Region, account string) error {
	path, body := "/v1/user-service/user/sendsmscode", map[string]string{"phone": account, "type": "login"}
	if region == user.Other {
		path, body = "/v1/user-service/user/sendemail/code", map[string]string{"email": account, "type": "codeLogin"}
	}
	return c.do(ctx, region, http.MethodPost, path, "", body, &struct{}{})
}

// uid 查询拓竹用户 ID，连接云端 MQTT 时用作用户名。
func (c *Client) uid(ctx context.Context, region user.Region, token string) (string, error) {
	var response struct {
		UID bambu.Opt[string] `json:"uid"`
	}
	err := c.do(ctx, region, http.MethodGet, "/v1/design-user-service/my/preference", token, nil, &response)
	return response.UID.V, err
}

// devices 返回账号下的所有打印机，以及拓竹云返回的错误说明。
func (c *Client) devices(ctx context.Context, u *user.User) ([]*Device, string, error) {
	var response struct {
		Error   bambu.Opt[string] `json:"error"`
		Devices []*Device         `json:"devices"`
	}
	if !hasToken(u) {
		return nil, "", errNoToken
	}
	err := c.do(ctx, u.BambuRegion, http.MethodGet, "/v1/iot-service/api/user/bind", *u.BambuToken, nil, &response)
	return response.Devices, strings.TrimSpace(response.Error.V), err
}

func hasToken(u *user.User) bool {
	return u.BambuToken != nil && strings.TrimSpace(*u.BambuToken) != ""
}

func (c *Client) tasks(ctx context.Context, u *user.User, query url.Values) (*TaskList, error) {
	if !hasToken(u) {
		return nil, errNoToken
	}
	var list *TaskList
	err := c.do(ctx, u.BambuRegion, http.MethodGet, "/v1/user-service/my/tasks?"+query.Encode(), *u.BambuToken, nil, &list)
	return list, err
}

func (c *Client) recent(ctx context.Context, u *user.User, limit int) ([]*Task, error) {
	list, err := c.tasks(ctx, u, url.Values{"offset": {"0"}, "limit": {strconv.Itoa(limit)}, "startTime": {"0"}, "endTime": {"0"}})
	if err != nil || list == nil {
		return nil, err
	}
	return list.Hits, nil
}

// Tasks 返回打印机的任务，最近开始的在前。limit 是查询账号下最近多少个任务，其中可能有其他打印机的。
func (c *Client) Tasks(ctx context.Context, u *user.User, deviceID string, limit int) ([]*Task, error) {
	tasks, err := c.recent(ctx, u, limit)
	if err != nil {
		return nil, err
	}
	tasks = slices.DeleteFunc(tasks, func(t *Task) bool { return t == nil || !t.DeviceID.Is(deviceID) || t.ID.V <= 0 })
	slices.SortStableFunc(tasks, func(a, b *Task) int { return b.Started().Compare(a.Started()) })
	return tasks, nil
}

// LatestTask 返回打印机最近开始的任务，没有时返回 nil。
func (c *Client) LatestTask(ctx context.Context, u *user.User, deviceID string) (*Task, error) {
	tasks, err := c.recent(ctx, u, 20)
	if err != nil {
		return nil, err
	}
	var latest *Task
	for _, task := range tasks {
		if task == nil || !task.DeviceID.Is(deviceID) {
			continue
		}
		if latest == nil || task.StartTime.V > latest.StartTime.V {
			latest = task
		}
	}
	return latest, nil
}

// TaskByID 在最近 100 个任务中查找，没有时返回 nil。
func (c *Client) TaskByID(ctx context.Context, u *user.User, id int64) (*Task, error) {
	tasks, err := c.recent(ctx, u, 100)
	for _, task := range tasks {
		if task != nil && task.ID.Is(types.ID(id)) {
			return task, nil
		}
	}
	return nil, err
}
