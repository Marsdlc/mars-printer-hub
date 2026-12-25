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
	Name        string `json:"name"`
	Status      int    `json:"status,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	SetCookie   string `json:"setCookie,omitempty"`
	Body        any    `json:"body,omitempty"`
	requestID   string // 仅供后续步骤引用，录制文件中不保存随机值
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

// Run 按顺序执行所有步骤。golden 为 nil 表示录制。
func Run(target Target, steps []Step, golden []Result) ([]Result, error) {
	clients := map[string]*http.Client{}
	results := make([]Result, 0, len(steps))
	var requestID string
	for i, step := range steps {
		step.Path = strings.ReplaceAll(step.Path, "{requestId}", requestID)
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
		if result.requestID != "" {
			requestID = result.requestID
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
	if len(data) > 0 {
		if strings.HasPrefix(step.Path, "/api/user/passkey/") && strings.HasSuffix(step.Path, "/options") {
			var start struct{ Data struct{ RequestID string } }
			if json.Unmarshal(data, &start) == nil {
				result.requestID = start.Data.RequestID
			}
		}
		result.Body = parse(data)
	}
	return result, nil
}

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

// 只替换对应字段且格式正确的随机值，其他字段仍逐字比较。
var randomFields = map[string]*regexp.Regexp{
	"challenge": regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`),
	"apiKey":    regexp.MustCompile(`^mph_[0-9a-f]{64}$`),
	"keyPrefix": regexp.MustCompile(`^mph_[0-9a-f]{8}$`),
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
		for key := range v {
			if text, ok := v[key].(string); ok && randomFields[key] != nil && randomFields[key].MatchString(text) {
				v[key] = "<" + key + ">"
				continue
			}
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
