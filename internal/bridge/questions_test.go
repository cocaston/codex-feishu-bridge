// Caston · 通过本机 WebSocket 核对原生答题、请求编号和旧卡片隔离。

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

func questionBridge(t *testing.T) (*bridge, *websocket.Conn) {
	t.Helper()
	peer := make(chan *websocket.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := websocket.Upgrader{}
		ws, err := u.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		peer <- ws
	}))
	t.Cleanup(srv.Close)
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	server := <-peer
	t.Cleanup(func() { ws.Close(); server.Close() })
	b := recoveryBridge(t)
	b.live[originalID] = session{ID: originalID, Turn: "turn"}
	b.native = &subscription{thread: originalID, turn: "turn", ws: ws, cancel: func() { ws.Close() }}
	return b, server
}

func event(method, id string, params object) codex.Packet {
	raw, _ := json.Marshal(params)
	return codex.Packet{ID: json.RawMessage(id), Method: method, Params: raw}
}

func askGroup(t *testing.T, b *bridge, id string) string {
	t.Helper()
	p := event("item/tool/requestUserInput", id, object{"threadId": originalID, "turnId": "turn", "itemId": "item" + id, "questions": []object{
		{"id": "color", "question": "颜色", "options": []object{{"label": "红"}, {"label": "蓝"}}},
		{"id": "size", "question": "尺寸"},
	}})
	b.nativeEvent(b.native, p)
	b.nativeEvent(b.native, p)
	if len(b.out) != 1 {
		t.Fatal("duplicate or missing card", len(b.out))
	}
	m := <-b.out
	for key, a := range b.actions {
		if a.group != nil && strings.Contains(m.content, key+":0") {
			return key
		}
	}
	t.Fatal("no active question")
	return ""
}

func checkReply(t *testing.T, peer *websocket.Conn, id, color, size string) {
	t.Helper()
	peer.SetReadDeadline(time.Now().Add(time.Second))
	var r struct {
		ID     json.RawMessage
		Method string
		Result struct {
			Answers map[string]struct{ Answers []string }
		}
	}
	if err := peer.ReadJSON(&r); err != nil {
		t.Fatal(err)
	}
	answers := r.Result.Answers
	if r.Method != "" || string(r.ID) != id || len(answers) != 2 || strings.Join(answers["color"].Answers, ",") != color || strings.Join(answers["size"].Answers, ",") != size {
		t.Fatal(r)
	}
}

func TestQuestionsOrderedOnce(t *testing.T) {
	b, peer := questionBridge(t)
	key := askGroup(t, b, "0")
	_, next := b.choose(key + ":1")
	data, _ := json.Marshal(next)
	if !strings.Contains(string(data), "2/2") || !strings.Contains(string(data), "尺寸") {
		t.Fatal("did not advance")
	}
	if result, _ := b.choose(key + ":0"); result != "" {
		t.Fatal("old card accepted")
	}
	b.route("大")
	checkReply(t, peer, "0", "蓝", "大")
	if len(b.inputs) > 0 {
		t.Fatal("answers became ordinary input")
	}
	b.nativeEvent(b.native, event("serverRequest/resolved", "", object{"requestId": 0, "threadId": originalID}))
	if len(b.actions) != 0 {
		t.Fatal("stale card")
	}
}

func TestQuestionsMixed(t *testing.T) {
	b, peer := questionBridge(t)
	askGroup(t, b, `"q"`)
	b.route("3")
	if !strings.Contains((<-b.out).content, "选项无效") {
		t.Fatal("invalid option")
	}
	b.receive("m1", "text", `{"text":"2"}`)
	b.receive("m1", "text", `{"text":"2"}`)
	b.receive("m2", "audio", `{"speech_to_text":"加急"}`)
	checkReply(t, peer, `"q"`, "蓝", "加急")
	if len(b.inputs) != 0 {
		t.Fatal("unexpected input")
	}
}

func TestQuestionsIsolated(t *testing.T) {
	b, peer := questionBridge(t)
	first := askGroup(t, b, "1")
	second := askGroup(t, b, "2")
	b.route("1")
	if !strings.Contains((<-b.out).content, "/answer "+second) {
		t.Fatal("ambiguous reply")
	}
	b.route("/answer " + first + " 1")
	b.nativeEvent(b.native, event("serverRequest/resolved", "", object{"threadId": originalID, "requestId": 2}))
	b.route("小")
	checkReply(t, peer, "1", "红", "小")
	if b.actions[second] != nil {
		t.Fatal("desktop reply did not close mobile card")
	}
}

func TestQuestionsDiscard(t *testing.T) {
	for _, reason := range []string{"stop", "switch", "expired", "end", "abort", "disconnect", "desktop", "complete"} {
		t.Run(reason, func(t *testing.T) {
			b, _ := questionBridge(t)
			key := askGroup(t, b, "5")
			switch reason {
			case "stop":
				b.route("/stop")
			case "switch":
				b.change("other", true, time.Now().UnixMilli())
			case "expired":
				b.actions[key].until = time.Now().Add(-time.Second)
				b.expire()
			case "end":
				b.sessionEnded(b.live[originalID])
			case "abort":
				var rec codex.Record
				rec.Timestamp = time.Now()
				rec.Payload.Type = "turn_aborted"
				rec.Payload.Turn = "turn"
				b.observe(b.live[originalID], rec)
			case "disconnect":
				b.detach()
			case "desktop":
				b.nativeEvent(b.native, event("serverRequest/resolved", "", object{"threadId": originalID, "requestId": 5}))
			case "complete":
				b.nativeEvent(b.native, event("turn/completed", "", object{"threadId": originalID, "turn": object{"id": "turn"}}))
			}
			if result, _ := b.choose(key + ":0"); result != "" || b.actions[key] != nil || len(b.inputs) > 0 {
				t.Fatal("stale answer accepted")
			}
		})
	}
}

func TestQuestionsRetry(t *testing.T) {
	b, peer := questionBridge(t)
	key := askGroup(t, b, "7")
	b.route(strings.Repeat("a", maxInputBytes))
	if b.actions[key] == nil {
		t.Fatal("oversized reply saved")
	}
	b.choose(key + ":0")
	for len(b.inputs) < cap(b.inputs) {
		b.inputs <- delivery{}
	}
	b.route(strings.Repeat("x", maxInputBytes))
	b.route("小")
	checkReply(t, peer, "7", "红", "小")
}

func TestSecretQuestion(t *testing.T) {
	b, _ := questionBridge(t)
	b.nativeEvent(b.native, event("item/tool/requestUserInput", "6", object{"threadId": originalID, "turnId": "turn", "itemId": "item", "questions": []object{{"id": "secret", "question": "private", "isSecret": true}}}))
	if len(b.actions) != 0 || len(b.out) != 1 || strings.Contains((<-b.out).content, "private") {
		t.Fatal("secret question forwarded")
	}
}
