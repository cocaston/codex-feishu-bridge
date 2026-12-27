// Caston · 验证首条命令、当前轮次中断和异步答题。

package bridge

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"codex-feishu-bridge/internal/codex"

	"github.com/gorilla/websocket"
)

func TestFirstCommand(t *testing.T) {
	for _, tc := range []struct {
		cmd, want string
		on        bool
	}{
		{"你好", "已开启", true}, {"/", "/esc", true}, {"/list", "在线会话", true}, {"/current", "eeeeeeee", true},
		{"/stop", "已暂停", false}, {"/esc", "没有运行", true}, {"/esc later", "单独发送", true}, {"/interrupt", "未知命令", true},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			b := recoveryBridge(t)
			b.live[originalID] = session{ID: originalID}
			b.state.On = false
			data, _ := json.Marshal(object{"text": tc.cmd})
			b.receive("1", "text", string(data))
			b.receive("1", "text", string(data))
			if b.state.On != tc.on || len(b.inputs) > 0 || len(b.out) != 1 || !strings.Contains((<-b.out).content, tc.want) {
				t.Fatal(tc.cmd)
			}
		})
	}
	b := recoveryBridge(t)
	b.live[originalID] = session{ID: originalID}
	b.state.On = false
	b.route("/queue later")
	if len(b.inputs) != 1 || len(b.out) != 0 || !b.state.On {
		t.Fatal("queue command was swallowed")
	}
	if j := <-b.inputs; j.text != "later" || j.mode != "queue" {
		t.Fatal(j)
	}
	for _, text := range []string{"esc", "ESC"} {
		b.route(text)
		if len(b.inputs) != 1 || (<-b.inputs).text != text {
			t.Fatal("plain text must not interrupt")
		}
	}
}

func TestEscapeBoundTurn(t *testing.T) {
	for _, switched := range []bool{false, true} {
		b := recoveryBridge(t)
		b.live[originalID] = session{ID: originalID, Turn: "old"}
		b.state.On = false
		ready, proceed, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer close(done)
			u := websocket.Upgrader{}
			ws, err := u.Upgrade(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer ws.Close()
			ws.SetReadDeadline(time.Now().Add(3 * time.Second))
			var m codex.Packet
			if ws.ReadJSON(&m) != nil || m.Method != "initialize" {
				t.Error("handshake failed")
				return
			}
			close(ready)
			<-proceed
			ws.WriteJSON(object{"id": 0, "result": object{}})
			var ack codex.Packet
			if ws.ReadJSON(&ack) != nil || ack.Method != "initialized" {
				t.Error("missing acknowledgement")
				return
			}
			var req codex.Packet
			err = ws.ReadJSON(&req)
			if switched {
				if err == nil {
					t.Error("interrupted the next turn")
				}
				return
			}
			var p struct{ ThreadID, TurnID string }
			if err != nil || req.Method != "turn/interrupt" || json.Unmarshal(req.Params, &p) != nil || p.ThreadID != originalID || p.TurnID != "old" {
				t.Error("wrong interrupt", err)
				return
			}
			ws.WriteJSON(object{"id": 1, "result": object{}})
		}))
		t.Setenv("CODEX_FEISHU_REMOTE", "ws"+strings.TrimPrefix(srv.URL, "http"))
		b.mu.Lock()
		b.route("/esc")
		b.mu.Unlock()
		select {
		case <-ready:
		case <-time.After(2 * time.Second):
			close(proceed)
			srv.Close()
			t.Fatal("no interrupt")
		}
		if switched {
			b.mu.Lock()
			b.live[originalID] = session{ID: originalID, Turn: "other"}
			b.mu.Unlock()
		}
		close(proceed)
		<-done
		srv.Close()
		if !b.state.On || len(b.actions) != 0 || len(b.inputs) != 0 {
			t.Fatal("unexpected confirmation or queue")
		}
	}
}

func TestAsyncQuestionRoundTrip(t *testing.T) {
	b, _ := questionBridge(t)
	p := event("item/completed", "", object{"threadId": originalID, "turnId": "turn", "item": object{
		"type": "agentMessage", "delivery": "async", "id": "call1", "questions": []object{{"title": "颜色", "options": []string{"红", "蓝"}}, {"title": "说明"}},
	}})
	b.nativeEvent(b.native, p)
	b.nativeEvent(b.native, p)
	b.nativeEvent(b.native, event("turn/completed", "", object{"threadId": originalID, "turn": object{"id": "turn", "status": "completed"}}))
	if len(b.out) != 1 || len(b.actions) != 1 {
		t.Fatal("async question was lost or duplicated")
	}
	b.route("2")
	if len(b.inputs) != 0 {
		t.Fatal("partial answers sent")
	}
	b.route("test")
	if len(b.inputs) != 1 {
		t.Fatal("missing answer")
	}
	job := <-b.inputs
	if job.mode != "answer" || !strings.Contains(job.text, `"answer":"蓝"`) || !strings.Contains(job.text, `[\"request_user_input_async\",\"call1\",1]`) || !strings.Contains(job.text, `"answer":"test"`) {
		t.Fatal(job.text)
	}
}

// Caston：会话列表区分已加载、已订阅和独立终端。未投递的消息不能随切换转给其他会话。
func TestConnectionLabels(t *testing.T) {
	b := recoveryBridge(t)
	const other = "11111111-2222-3333-4444-555555555555"
	s := session{ID: originalID, Updated: 4}
	b.live[s.ID] = s
	b.live[other] = session{ID: other, Updated: 3}
	if !strings.Contains(b.unavailableMessage(s), "连接待确认") {
		t.Fatal("unknown connection")
	}
	b.loaded = map[string]bool{"offline": true}
	if !strings.Contains(b.unavailableMessage(s), "本机没有共享会话") {
		t.Fatal("advertised unavailable thread")
	}
	b.loaded[other] = true
	if !strings.Contains(b.unavailableMessage(s), "/list") {
		t.Fatal("no usable target")
	}
	b.route("/list")
	menu := (<-b.out).content
	if !strings.Contains(menu, "[eeeeeeee] · 独立 CLI") || !strings.Contains(menu, "[55555555] · 共享 CLI") {
		t.Fatal(menu)
	}
	b.route("/switch 55555555")
	if msg := (<-b.out).content; !strings.Contains(msg, "共享 CLI") || b.state.Thread != other || len(b.inputs) != 0 {
		t.Fatal(msg)
	}
	b.route("/current")
	if msg := (<-b.out).content; !strings.Contains(msg, "共享 CLI") {
		t.Fatal(msg)
	}
}
