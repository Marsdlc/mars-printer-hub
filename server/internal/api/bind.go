package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

const maxJSONBody = 2 << 20

// Bind 读取 JSON 请求体并校验。T 的指针实现 Validate() error 时会自动调用。
func Bind[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	var value T
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBody)).Decode(&value); err != nil {
		// 错误内容可能包含请求中的密码，只记录类型
		slog.Warn("请求体无法解析", "method", r.Method, "path", r.URL.Path)
		return value, errSystem
	}
	if validator, ok := any(&value).(interface{ Validate() error }); ok {
		return value, validator.Validate()
	}
	return value, nil
}

// BindRequired 与 Bind 相同，但必填的请求体不能是 JSON null。
func BindRequired[T any](w http.ResponseWriter, r *http.Request) (*T, error) {
	body, err := Bind[*T](w, r)
	if err != nil {
		return nil, err
	}
	if body == nil {
		return nil, errSystem
	}
	if validator, ok := any(body).(interface{ Validate() error }); ok {
		return body, validator.Validate()
	}
	return body, nil
}

// QueryID 读取必填的 ID 查询参数，缺少或格式错误时返回 HTTP 400。
func QueryID(r *http.Request, name string) (types.ID, error) { return parseID(r.URL.Query().Get(name)) }

// PathID 读取路径中的 ID。
func PathID(r *http.Request, name string) (types.ID, error) { return parseID(r.PathValue(name)) }

// ErrFormat 表示路径或查询参数无法解析。
var ErrFormat = Fail(CodeParams, "参数格式不正确")

func parseID(text string) (types.ID, error) {
	if text == "" {
		return 0, StatusError(http.StatusBadRequest)
	}
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, ErrFormat
	}
	return types.ID(value), nil
}

// Check 依次执行校验，返回第一个失败的错误。用法：
//
//	return api.Check(api.NotBlank(d.Name, "名称不能为空"), api.Length(d.Name, 1, 16, "名称太长"))
func Check(results ...error) error {
	for _, err := range results {
		if err != nil {
			return err
		}
	}
	return nil
}

func when(failed bool, message string) error {
	if failed {
		return Fail(CodeParams, message)
	}
	return nil
}

// Blank 判断文本是否为空或只有空白，nil 也算空。
func Blank(value *string) bool { return value == nil || strings.TrimSpace(*value) == "" }

// NotBlank 要求文本不为空。
func NotBlank(value *string, message string) error { return when(Blank(value), message) }

// NotNil 要求字段存在。
func NotNil[T any](value *T, message string) error { return when(value == nil, message) }

// Length 限制文本长度，nil 视为通过。长度按 UTF-16 计算，与 Java 和浏览器一致。
func Length(value *string, minimum, maximum int, message string) error {
	if value == nil {
		return nil
	}
	length := len(utf16.Encode([]rune(*value)))
	return when(length < minimum || length > maximum, message)
}

// Match 要求文本符合正则，nil 视为通过。
func Match(value *string, pattern *regexp.Regexp, message string) error {
	return when(value != nil && !pattern.MatchString(*value), message)
}

var emailPattern = regexp.MustCompile("^(?i)[a-z0-9!#$%&'*+/=?^_`{|}~\\x{80}-\\x{ffff}-]+(\\.[a-z0-9!#$%&'*+/=?^_`{|}~\\x{80}-\\x{ffff}-]+)*" +
	"@[a-z0-9\\x{80}-\\x{ffff}]([a-z0-9\\x{80}-\\x{ffff}-]*[a-z0-9\\x{80}-\\x{ffff}])?(\\.[a-z0-9\\x{80}-\\x{ffff}]([a-z0-9\\x{80}-\\x{ffff}-]*[a-z0-9\\x{80}-\\x{ffff}])?)*$")

// Email 校验邮箱格式，nil 和空文本视为通过。
func Email(value *string, message string) error {
	return when(value != nil && *value != "" && !emailPattern.MatchString(*value), message)
}
