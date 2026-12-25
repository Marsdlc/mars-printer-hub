// Package contract 用同一组请求访问 Java 版和 Go 版，比较接口行为是否一致。
//
// 用例在 testdata/contract/cases，Java 版的响应保存在 testdata/contract/golden。
// 时间、令牌等每次都变的值会换成占位符，占位符保留格式，所以时间格式不同也会被发现。
package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"regexp"
	"strings"
	"time"
)

// Step 是一次请求。Client 相同的步骤共用 Cookie，用来模拟多个浏览器。
type Step struct {
	Name    string            `json:"name"`
	Client  string            `json:"client"`
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    json.RawMessage   `json:"body,omitempty"`
	// RawBody 用于发送不合法的 JSON。
	RawBody string `json:"rawBody,omitempty"`
	// Deviation 说明 Go 版有意与 Java 版不同的原因，Expect 是 Go 版应返回的结果。
	Deviation string  `json:"deviation,omitempty"`
	Expect    *Result `json:"expect,omitempty"`
}

// Result 是去掉易变内容后的响应。
type Result struct {
	Name        string `json:"name"`
	Status      int    `json:"status"`
	ContentType string `json:"contentType,omitempty"`
	SetCookie   string `json:"setCookie,omitempty"`
	Body        any    `json:"body,omitempty"`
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

// Run 按顺序执行所有步骤。
func Run(baseURL string, steps []Step) ([]Result, error) {
	clients := map[string]*http.Client{}
	results := make([]Result, 0, len(steps))
	for _, step := range steps {
		client := clients[step.Client]
		if client == nil {
			jar, _ := cookiejar.New(nil)
			client = &http.Client{Jar: jar, Timeout: 30 * time.Second,
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			clients[step.Client] = client
		}
		result, err := do(client, baseURL, step)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", step.Name, err)
		}
		results = append(results, result)
	}
	return results, nil
}

func do(client *http.Client, baseURL string, step Step) (Result, error) {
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
	var parsed any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if len(data) > 0 && decoder.Decode(&parsed) == nil {
		result.Body = Normalize(parsed)
	} else if len(data) > 0 {
		result.Body = Normalize(string(data))
	}
	return result, nil
}

var volatile = []struct {
	pattern     *regexp.Regexp
	replacement string
}{
	{regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}\+00:00`), "<时间 毫秒 +00:00>"},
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
		for key := range v {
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
		want := golden[i]
		if step.Expect != nil {
			want = *step.Expect
			want.Name = step.Name
		}
		wantJSON, _ := json.MarshalIndent(want, "", "  ")
		actualJSON, _ := json.MarshalIndent(actual[i], "", "  ")
		if !bytes.Equal(wantJSON, actualJSON) {
			differences = append(differences, fmt.Sprintf("【%s】%s %s\n应为 %s\n实际 %s", step.Name, step.Method, step.Path, wantJSON, actualJSON))
		}
	}
	return differences
}
