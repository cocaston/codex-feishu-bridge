// Caston · 验证中断后入队未执行、并发发送和旧绑定保护。

package bridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"codex-feishu-bridge/internal/codex"

	"github.com/gorilla/websocket"
)

func TestQueueRecovery(t *testing.T) {
	for _, tc := range []struct {
		name, status          string
		wantStart, wantNotice bool
	}{
		{"interrupted", "idle", true, false}, {"burst", "idle", true, false}, {"second", "idle", false, false},
		{"alreadyConsumed", "idle", false, false}, {"busy", "active", false, false}, {"offline", "notLoaded", false, true},
		{"unrelated", "idle", false, true}, {"switched", "idle", false, false}, {"timeout", "idle", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := recoveryBridge(t)
			s := session{ID: originalID}
			b.live[s.ID] = s
			job := delivery{s: s, tag: id(), epoch: b.state.Changed}
			msg := prefix + job.tag[:12] + "】\nnew"
			later := prefix + "other】\nsecond"
			b.queued = map[string]time.Time{digest(msg): time.Now().Add(time.Minute)}
			if tc.name == "burst" || tc.name == "second" {
				b.queued[digest(later)] = time.Now().Add(time.Minute)
			}
			if tc.name == "switched" {
				b.state.Changed++
			}
			var starts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				u := websocket.Upgrader{}
				c, err := u.Upgrade(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer c.Close()
				for {
					var req struct {
						ID     int
						Method string
						Params object
					}
					if c.ReadJSON(&req) != nil {
						return
					}
					result := object{}
					switch req.Method {
					case "initialize":
					case "initialized":
						continue
					case "thread/queue/list":
						items := []object{{"id": "first", "input": []object{{"text": msg}}}}
						if tc.name == "alreadyConsumed" {
							items = nil
						}
						if tc.name == "burst" || tc.name == "second" || tc.name == "unrelated" {
							items = append(items, object{"id": "second", "input": []object{{"text": later}}})
						}
						result["data"] = items
					case "thread/read":
						result["thread"] = object{"status": object{"type": tc.status}}
					case "thread/queue/start":
						if req.Params["queuedSubmissionId"] != "first" || req.Params["threadId"] != s.ID {
							t.Error("wrong target")
						}
						starts.Add(1)
						if tc.name == "timeout" {
							return
						}
					default:
						t.Error("unexpected request", req.Method)
						return
					}
					if c.WriteJSON(object{"id": req.ID, "result": result}) != nil {
						return
					}
				}
			}))
			defer server.Close()
			t.Setenv("CODEX_FEISHU_REMOTE", "ws"+strings.TrimPrefix(server.URL, "http"))
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			input := msg
			if tc.name == "second" {
				input = later
			}
			notice := b.startQueued(ctx, job, input)
			want := int32(0)
			if tc.wantStart || tc.name == "timeout" {
				want = 1
			}
			if starts.Load() != want || (notice != "") != tc.wantNotice {
				t.Fatalf("starts=%d notice=%q", starts.Load(), notice)
			}
		})
	}
}

func TestCLIQueueConfirmation(t *testing.T) {
	t.Setenv("CODEX_FEISHU_REMOTE", "")
	b := recoveryBridge(t)
	job := delivery{s: session{ID: originalID}, epoch: b.state.Changed}
	msg := mobilePrompt(prefix+"abcdef012345】", "test")
	b.queued = map[string]time.Time{digest(msg): time.Now().Add(time.Minute)}
	if notice := b.startQueued(context.Background(), job, msg); notice == "" {
		t.Fatal("unconfirmed queue")
	}
	var rec codex.Record
	rec.Payload.Role = "user"
	rec.Payload.Content = []struct{ Text string }{{msg}}
	b.observe(session{ID: "other"}, rec)
	if len(b.queued) != 1 {
		t.Fatal("wrong thread acknowledgement")
	}
	b.observe(job.s, rec)
	if len(b.queued) != 0 || !b.state.On || b.startQueued(context.Background(), job, msg) != "" {
		t.Fatal("mobile message acknowledged incorrectly")
	}
}
