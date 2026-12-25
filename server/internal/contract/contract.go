// Package contract 用同一组请求访问 Java 版和 Go 版，比较接口行为是否一致。
//
// 用例在 testdata/contract/cases，Java 版的响应保存在 testdata/contract/golden。
// 时间、令牌等每次都变的值会换成占位符，占位符保留格式，所以时间格式不同也会被发现。
package contract

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/fakeprinter"
)

// Step 是一次请求。Client 相同的步骤共用 Cookie，用来模拟多个浏览器。
type Step struct {
	Name    string            `json:"name"`
	Client  string            `json:"client"`
	Method  string            `json:"method,omitempty"`
	Path    string            `json:"path,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    json.RawMessage   `json:"body,omitempty"`
	// RawBody 用于发送不合法的 JSON。
	RawBody string `json:"rawBody,omitempty"`
	// SQL 直接写入测试数据，SQLite 和 MySQL 都要能执行。
	SQL []string `json:"sql,omitempty"`
	// Publish 让假打印机发送消息。
	Publish *Publish `json:"publish,omitempty"`
	// Commands 比较这台打印机到目前为止收到的控制指令。
	Commands string `json:"commands,omitempty"`
	// Deviation 说明 Go 版有意与 Java 版不同的原因，Expect 是 Go 版应返回的结果。
	Deviation string  `json:"deviation,omitempty"`
	Expect    *Result `json:"expect,omitempty"`
}

// Publish 是假打印机要发送的消息。
type Publish struct {
	DeviceID string            `json:"deviceId"`
	Messages []json.RawMessage `json:"messages"`
}

// Target 是被测试的服务。DB 和 Printers 只在用例需要时提供。
type Target struct {
	BaseURL  string
	DB       *sql.DB
	Printers *fakeprinter.Printers
}

// Result 是去掉易变内容后的响应。
type Result struct {
	// 供后续删除步骤引用，不写入录制结果。
	firstDraftID string
	Name         string `json:"name"`
	Status       int    `json:"status,omitempty"`
	ContentType  string `json:"contentType,omitempty"`
	SetCookie    string `json:"setCookie,omitempty"`
	Body         any    `json:"body,omitempty"`
}

// Load 读取 JSON 文件。
func Load[T any](path string) (T, error) {
	var v T
	data, err := os.ReadFile(path)
	if err != nil {
		return v, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&v); err != nil {
		return v, fmt.Errorf("%s: %w", path, err)
	}
	return v, nil
}

// 状态通过 MQTT 异步到达：录制时固定等待，比较时反复请求，直到一致或超时。
const (
	settle  = 1500 * time.Millisecond
	timeout = 3 * time.Second
)

// mockScale 只在 SQL 引用 {{scaleURL}} 时启动，Java 录制与 Go 重放使用同一个模拟响应。
func mockScale() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/states/sensor.test" || r.Header.Get("Authorization") != "Bearer synthetic-ha-token" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"entity_id":"sensor.test","state":"125.125","attributes":{"unit_of_measurement":"g"}}`)
	}))
}

// Run 按顺序执行所有步骤。golden 为 nil 表示录制。
func Run(target Target, steps []Step, golden []Result) ([]Result, error) {
	clients := map[string]*http.Client{}
	var scale *httptest.Server
	var draftID string
	results := make([]Result, 0, len(steps))
	for i, step := range steps {
		if strings.Contains(step.Path, "{{draftID}}") {
			if draftID == "" {
				return nil, fmt.Errorf("%s: 未取得草稿 ID", step.Name)
			}
			step.Path = strings.ReplaceAll(step.Path, "{{draftID}}", draftID)
		}
		for j, statement := range step.SQL {
			if strings.Contains(statement, "{{scaleURL}}") {
				if scale == nil {
					scale = mockScale()
					defer scale.Close()
				}
				step.SQL = append([]string(nil), step.SQL...)
				step.SQL[j] = strings.ReplaceAll(statement, "{{scaleURL}}", scale.URL)
			}
		}
		client := clients[step.Client]
		if client == nil {
			jar, _ := cookiejar.New(nil)
			client = &http.Client{Jar: jar, Timeout: 60 * time.Second,
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			clients[step.Client] = client
		}
		result, err := do(client, target, step)
		if repeatable := step.Method == http.MethodGet || step.Commands != ""; target.Printers != nil && repeatable && i < len(golden) {
			for deadline := time.Now().Add(timeout); err == nil && time.Now().Before(deadline) && !same(step, golden[i], result); {
				time.Sleep(50 * time.Millisecond)
				result, err = do(client, target, step)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", step.Name, err)
		}
		if golden == nil && step.Publish != nil {
			time.Sleep(settle)
		}
		if result.firstDraftID != "" {
			draftID = result.firstDraftID
		}
		results = append(results, result)
	}
	return results, nil
}

func do(client *http.Client, target Target, step Step) (Result, error) {
	switch {
	case step.SQL != nil:
		for _, statement := range step.SQL {
			if _, err := target.DB.Exec(statement); err != nil {
				return Result{}, fmt.Errorf("%s: %w", statement, err)
			}
		}
		return Result{Name: step.Name}, nil
	case step.Publish != nil:
		for _, message := range step.Publish.Messages {
			if err := target.Printers.Publish(step.Publish.DeviceID, message); err != nil {
				return Result{}, err
			}
		}
		return Result{Name: step.Name}, nil
	case step.Commands != "":
		data, err := json.Marshal(target.Printers.Commands(step.Commands))
		if err != nil {
			return Result{}, err
		}
		return Result{Name: step.Name, Body: parse(data)}, nil
	}
	return request(client, target.BaseURL, step)
}

func parse(data []byte) any {
	var parsed any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if decoder.Decode(&parsed) == nil {
		return Normalize(parsed)
	}
	return Normalize(string(data))
}

func request(client *http.Client, baseURL string, step Step) (Result, error) {
	var body io.Reader
	switch {
	case step.RawBody != "":
		body = strings.NewReader(step.RawBody)
	case step.Body != nil:
		body = bytes.NewReader(step.Body)
	}
	request, err := http.NewRequest(step.Method, baseURL+step.Path, body)
	if err != nil {
		return Result{}, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	for key, value := range step.Headers {
		request.Header.Set(key, value)
	}
	response, err := client.Do(request)
	if err != nil {
		return Result{}, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return Result{}, err
	}
	result := Result{
		Name:        step.Name,
		Status:      response.StatusCode,
		ContentType: strings.ReplaceAll(response.Header.Get("Content-Type"), " ", ""),
		SetCookie:   cookies(response),
	}
	if step.Path == "/api/order/draft/list" {
		var response struct{ Data []struct{ ID string } }
		if json.Unmarshal(data, &response) == nil && len(response.Data) > 0 && draftIDPattern.MatchString(response.Data[0].ID) {
			result.firstDraftID = response.Data[0].ID
		}
	}
	if len(data) > 0 {
		result.Body = parse(data)
	}
	return result, nil
}

var draftIDPattern = regexp.MustCompile(`^[0-9]{19}$`)

var volatile = []struct {
	pattern     *regexp.Regexp
	replacement string
}{
	{regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}\+00:00`), "<时间 毫秒 +00:00>"},
	{regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?$`), "<本地时间>"},
	{regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`), "<uuid>"},
}

// cookies 只比较名称、内容、有效期和路径。Go 版额外加了 HttpOnly 和 SameSite，由单独的测试检查。
func cookies(response *http.Response) string {
	var parts []string
	for _, c := range response.Cookies() {
		if c.MaxAge < 0 {
			parts = append(parts, fmt.Sprintf("删除 %s; Path=%s", c.Name, c.Path))
		} else {
			parts = append(parts, fmt.Sprintf("%s=%s; Max-Age=%d; Path=%s", c.Name, Normalize(c.Value), c.MaxAge, c.Path))
		}
	}
	return strings.Join(parts, " | ")
}

// Normalize 递归替换易变内容。
func Normalize(value any) any {
	switch v := value.(type) {
	case string:
		for _, rule := range volatile {
			v = rule.pattern.ReplaceAllString(v, rule.replacement)
		}
		return v
	case json.Number:
		// 10.00 和 10 对前端没有区别
		if text := v.String(); strings.Contains(text, ".") && !strings.ContainsAny(text, "eE") {
			return json.Number(strings.TrimSuffix(strings.TrimRight(text, "0"), "."))
		}
		return v
	case []any:
		for i := range v {
			v[i] = Normalize(v[i])
		}
		return v
	case map[string]any:
		// 草稿的雪花 ID 每次不同，仍要检查大整数是否以字符串输出。
		if _, draft := v["consumables"]; draft {
			if id, ok := v["id"].(string); ok && draftIDPattern.MatchString(id) {
				v["id"] = "<草稿ID>"
			}
		}
		// 以当天为基准比较日期，保留天数、顺序和每日金额的检查。
		if days, ok := v["recent30DaysInboundStats"].([]any); ok {
			today, _ := time.Parse(time.DateOnly, time.Now().Format(time.DateOnly))
			for _, value := range days {
				day, _ := value.(map[string]any)
				date, _ := day["date"].(string)
				if d, err := time.Parse(time.DateOnly, date); err == nil {
					day["date"] = fmt.Sprintf("<%d天前>", int(today.Sub(d)/(24*time.Hour)))
				}
			}
		}
		for key := range v {
			if number, ok := v[key].(json.Number); ok && key == "lastUpdateTime" && len(number) == 13 {
				v[key] = "<毫秒时间戳>"
				continue
			}
			v[key] = Normalize(v[key])
		}
		return v
	default:
		return value
	}
}

// Diff 返回不一致的步骤说明，全部一致时为空。
func Diff(steps []Step, golden, actual []Result) []string {
	var differences []string
	if len(golden) != len(steps) || len(actual) != len(steps) {
		return []string{fmt.Sprintf("步骤数不一致：用例 %d，对照 %d，实际 %d，请重新录制对照数据", len(steps), len(golden), len(actual))}
	}
	for i, step := range steps {
		if same(step, golden[i], actual[i]) {
			continue
		}
		want := expected(step, golden[i])
		wantJSON, _ := json.MarshalIndent(want, "", "  ")
		actualJSON, _ := json.MarshalIndent(actual[i], "", "  ")
		differences = append(differences, fmt.Sprintf("【%s】%s %s\n应为 %s\n实际 %s", step.Name, step.Method, step.Path, wantJSON, actualJSON))
	}
	return differences
}

// expected 返回步骤的应有结果，有意不同时以用例中的 Expect 为准。
func expected(step Step, golden Result) Result {
	if step.Expect == nil {
		return golden
	}
	want := *step.Expect
	want.Name = step.Name
	return want
}

func same(step Step, golden, actual Result) bool {
	want, _ := json.Marshal(expected(step, golden))
	got, _ := json.Marshal(actual)
	return bytes.Equal(want, got)
}
