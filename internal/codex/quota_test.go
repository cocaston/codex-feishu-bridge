// Caston · 使用回环测试服务，核对拆包后账号归属判断和额度查询顺序。

package codex

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestQuotaRequiresMatchingAccount(t *testing.T) {
	var reads, limits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		for {
			var req Packet
			if conn.ReadJSON(&req) != nil {
				return
			}
			response := object{}
			switch req.Method {
			case "initialize":
			case "initialized":
				continue
			case "account/read":
				reads.Add(1)
				response = object{"account": object{"type": "chatgpt"}, "userId": "owner", "workspaceRouting": object{"chatgptAccountId": "account"}}
			case "account/rateLimits/read":
				limits.Add(1)
				response = object{"rateLimits": object{"primary": object{"usedPercent": 25, "windowDurationMins": 300}}}
			default:
				t.Errorf("unexpected RPC %q", req.Method)
				return
			}
			if err := conn.WriteJSON(object{"id": req.ID, "result": response}); err != nil {
				t.Error(err)
				return
			}
		}
	}))
	defer server.Close()
	t.Setenv("CODEX_FEISHU_REMOTE", "ws"+strings.TrimPrefix(server.URL, "http"))
	for _, tc := range []struct {
		name          string
		session       Session
		want          string
		reads, limits int32
	}{
		{"other provider", Session{Provider: "other", User: "owner"}, "", 0, 0},
		{"missing identity", Session{Provider: "openai"}, "", 0, 0},
		{"different user", Session{Provider: "openai", User: "other", Account: "account"}, "", 1, 0},
		{"different workspace", Session{Provider: "openai", User: "owner", Account: "other"}, "", 1, 0},
		{"matched", Session{Provider: "openai", User: "owner", Account: "account"}, "5小时剩 75%", 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads.Store(0)
			limits.Store(0)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			got := Client{}.Quota(ctx, tc.session)
			if got != tc.want || reads.Load() != tc.reads || limits.Load() != tc.limits {
				t.Fatalf("quota=%q account reads=%d limit reads=%d", got, reads.Load(), limits.Load())
			}
		})
	}
}
