package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type stubAdmin struct{ err error }

func (a stubAdmin) RequireAdminIntranet(context.Context) error { return a.err }

type stubAuth struct{}

func (stubAuth) Authenticate(*http.Request) (types.ID, error) { return 1, nil }

func TestAllChannelsHTTPRequests(t *testing.T) {
	t.Run("bark", func(t *testing.T) {
		var gotPath, gotContentType string
		var gotBody map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotContentType = r.Header.Get("Content-Type")
			data, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(data, &gotBody)
			w.Write([]byte(`{"code":200,"message":"success"}`))
		}))
		defer server.Close()

		s := &barkSender{serverURL: server.URL, deviceKey: "devkey123", client: server.Client()}
		res := dispatch(t.Context(), s, Paused("一号机"))
		if !res.Success || res.Channel != "bark" {
			t.Fatalf("发送失败：%+v", res)
		}
		if gotPath != "/devkey123" || gotContentType != "application/json" {
			t.Fatalf("请求路径或类型不对：path=%s ct=%s", gotPath, gotContentType)
		}
		if gotBody["title"] != "⏸️ 打印暂停" || gotBody["sound"] != "alarm" || gotBody["group"] != "Mars Printer Hub" {
			t.Fatalf("Bark 请求体不符：%+v", gotBody)
		}
	})

	t.Run("feishu with sign", func(t *testing.T) {
		var gotBody map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(data, &gotBody)
			w.Write([]byte(`{"StatusCode":0,"msg_id":"om_123"}`))
		}))
		defer server.Close()

		s := &feishuSender{webhookURL: server.URL, secret: "my-secret", client: server.Client()}
		res := dispatch(t.Context(), s, Finished("一号机"))
		if !res.Success || res.MessageID == nil || *res.MessageID != "om_123" {
			t.Fatalf("发送失败：%+v", res)
		}
		if gotBody["msg_type"] != "text" {
			t.Fatalf("msg_type 不符：%v", gotBody["msg_type"])
		}
		tsStr, _ := gotBody["timestamp"].(string)
		sign, _ := gotBody["sign"].(string)
		var ts int64
		if err := json.Unmarshal([]byte(tsStr), &ts); err != nil {
			t.Fatalf("timestamp 无效：%q", tsStr)
		}
		if want := feishuSign(ts, "my-secret"); sign != want {
			t.Fatalf("飞书签名不符：got=%s want=%s", sign, want)
		}
		contentMap := gotBody["content"].(map[string]any)
		text := contentMap["text"].(string)
		if !strings.Contains(text, "打印完成") || !strings.Contains(text, "来源: Mars Printer Hub") {
			t.Fatalf("飞书文本内容不符：%q", text)
		}
	})

	t.Run("telegram", func(t *testing.T) {
		var gotPath string
		var gotBody map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			data, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(data, &gotBody)
			w.Write([]byte(`{"ok":true,"result":{"message_id":42}}`))
		}))
		defer server.Close()

		s := &telegramSender{baseURL: server.URL, botToken: "bot123:ABC", chatID: "999", client: server.Client()}
		res := dispatch(t.Context(), s, Paused("P1S_1"))
		if !res.Success || res.MessageID == nil || *res.MessageID != "telegram_42" {
			t.Fatalf("发送失败：%+v", res)
		}
		if gotPath != "/bot123:ABC/sendMessage" {
			t.Fatalf("路径不符：%s", gotPath)
		}
		if gotBody["chat_id"] != "999" || gotBody["parse_mode"] != "Markdown" || gotBody["disable_web_page_preview"] != true {
			t.Fatalf("Telegram 请求体不符：%+v", gotBody)
		}
		text := gotBody["text"].(string)
		if !strings.Contains(text, `P1S\_1`) {
			t.Fatalf("Markdown 未转义：%q", text)
		}
	})

	t.Run("gotify", func(t *testing.T) {
		var gotPath, gotKey string
		var gotBody map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotKey = r.Header.Get("X-Gotify-Key")
			data, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(data, &gotBody)
			w.Write([]byte(`{"id":77}`))
		}))
		defer server.Close()

		s := &gotifySender{serverURL: server.URL, appToken: "app-tok", priority: intPtr(5), client: server.Client()}
		res := dispatch(t.Context(), s, Paused("一号机"))
		if !res.Success || res.MessageID == nil || *res.MessageID != "gotify_77" {
			t.Fatalf("发送失败：%+v", res)
		}
		if gotPath != "/message" || gotKey != "app-tok" {
			t.Fatalf("Gotify 请求不符：path=%s key=%s", gotPath, gotKey)
		}
		if gotBody["title"] != "⏸️ 打印暂停" || gotBody["priority"].(float64) != 2 {
			t.Fatalf("Gotify 请求体不符：%+v", gotBody)
		}
	})
}

func TestTemplatesContent(t *testing.T) {
	if m := SlotUnbound("P1S", 0, 2); !strings.Contains(m.Content, "AMS：AMS A\n槽位序号： 3") {
		t.Fatalf("SlotUnbound 内容不符：%q", m.Content)
	}
	if m := SlotEmpty("P1S", 128, 0); !strings.Contains(m.Content, "AMS：HT A\n槽位序号： 1") {
		t.Fatalf("SlotEmpty 内容不符：%q", m.Content)
	}
	if m := HumidityHigh("P1S", 1); !strings.Contains(m.Content, "AMS编号：B") {
		t.Fatalf("HumidityHigh 内容不符：%q", m.Content)
	}
	if m := HumidityHigh("P1S", 9); !strings.Contains(m.Content, "AMS编号：未知") {
		t.Fatalf("HumidityHigh 未知编号不符：%q", m.Content)
	}
	if m := FilamentNotBound("P1S", 5); !strings.Contains(m.Content, "AMS：AMS B\n槽位序号：2") {
		t.Fatalf("FilamentNotBound 内容不符：%q", m.Content)
	}
	if m := FilamentNotFound("P1S", 42); !strings.Contains(m.Content, "耗材id：42") {
		t.Fatalf("FilamentNotFound 内容不符：%q", m.Content)
	}
	petg := "PETG"
	if m := FilamentMismatch("P1S", 0, "PLA", &petg, "白色"); !strings.Contains(m.Content, "任务需要：PLA\n实际绑定：PETG\n耗材名称：白色") {
		t.Fatalf("FilamentMismatch 内容不符：%q", m.Content)
	}
	if m := FilamentInsufficient("P1S", 254, "白色", 100.5, 40.25); !strings.Contains(m.Content, "AMS：外挂料盘") || !strings.Contains(m.Content, "缺少重量：60.25g") {
		t.Fatalf("FilamentInsufficient 内容不符：%q", m.Content)
	}
	if m := Reconnected(0, 0); m.Content != "" {
		t.Fatalf("Reconnected(0,0) 应为空：%q", m.Content)
	}
	if m := Reconnected(2, 0); m.Title != "✅ MQTT 重连成功" {
		t.Fatalf("Reconnected(2,0) 标题不符：%q", m.Title)
	}
	if m := Reconnected(0, 1); m.Title != "❌ MQTT 重连失败" {
		t.Fatalf("Reconnected(0,1) 标题不符：%q", m.Title)
	}
	if m := Reconnected(1, 1); m.Title != "⚠️ MQTT 重连部分成功" {
		t.Fatalf("Reconnected(1,1) 标题不符：%q", m.Title)
	}
}

func TestAsyncNotifyIsolationAndGracefulShutdown(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		var failingHits, goodHits atomic.Int32
		var mu sync.Mutex
		var receivedOrder []string

		badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			failingHits.Add(1)
			mu.Lock()
			receivedOrder = append(receivedOrder, "bad")
			mu.Unlock()
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer badServer.Close()

		goodServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(50 * time.Millisecond)
			goodHits.Add(1)
			mu.Lock()
			receivedOrder = append(receivedOrder, "good")
			mu.Unlock()
			w.Write([]byte(`{"StatusCode":0,"msg_id":"ok"}`))
		}))
		defer goodServer.Close()

		if _, err := db.Exec(`UPDATE sys_notification_config SET enabled = 1, sort = 10, config = ? WHERE channel = 'bark'`,
			`{"serverUrl":"`+badServer.URL+`","deviceKey":"k"}`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE sys_notification_config SET enabled = 1, sort = 20, config = ? WHERE channel = 'feishu'`,
			`{"webhookUrl":"`+goodServer.URL+`","secret":""}`); err != nil {
			t.Fatal(err)
		}

		svc := NewService(t.Context(), db, settings.NewStore(db), false)
		start := time.Now()
		svc.Notify(Paused("一号机"))
		if elapsed := time.Since(start); elapsed > 40*time.Millisecond {
			t.Fatalf("Notify 不应阻塞调用方，耗时 %v", elapsed)
		}
		// 关闭时应等待队列里的消息发完
		svc.Close()

		if failingHits.Load() != 1 || goodHits.Load() != 1 {
			t.Fatalf("预期失败渠道和正常渠道各调用一次：bad=%d good=%d", failingHits.Load(), goodHits.Load())
		}
		mu.Lock()
		defer mu.Unlock()
		if len(receivedOrder) != 2 || receivedOrder[0] != "bad" || receivedOrder[1] != "good" {
			t.Fatalf("发送顺序应按 sort 排序：%v", receivedOrder)
		}
	})
}

func TestObserveOnlyBlocksNotifications(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		var hits atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.Write([]byte(`{"code":200}`))
		}))
		defer server.Close()

		if _, err := db.Exec(`UPDATE sys_notification_config SET enabled = 1, config = ? WHERE channel = 'bark'`,
			`{"serverUrl":"`+server.URL+`","deviceKey":"k"}`); err != nil {
			t.Fatal(err)
		}
		svc := NewService(t.Context(), db, settings.NewStore(db), true)
		defer svc.Close()

		svc.Notify(Paused("一号机"))

		router := api.NewRouter(stubAuth{}, nil, http.NotFoundHandler())
		svc.Register(router, stubAdmin{})
		req := httptest.NewRequest(http.MethodPost, "/api/notification/config/bark/test",
			strings.NewReader(`{"serverUrl":"`+server.URL+`","deviceKey":"k"}`))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		var resp struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Code != api.CodeForbidden || resp.Message != "只读模式不发送通知" {
			t.Fatalf("只读模式测试接口返回不符：%+v", resp)
		}
		svc.Close()
		if hits.Load() != 0 {
			t.Fatalf("只读模式不应发送任何通知，实际发送 %d 次", hits.Load())
		}
	})
}
