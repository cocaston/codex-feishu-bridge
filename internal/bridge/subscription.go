// Caston · 维护绑定会话的原生订阅及事件分发。

package bridge

import (
	"context"
	"encoding/json"
	"time"

	"codex-feishu-bridge/internal/codex"

	"github.com/gorilla/websocket"
)

type subscription struct {
	thread string
	turn   string
	ready  chan struct{}
	cancel context.CancelFunc
	ws     *websocket.Conn
}

func (b *bridge) modeLabel(s session) string {
	switch {
	case b.native != nil && b.native.thread == s.ID && b.native.ws != nil:
		return "手机优先"
	case b.loaded == nil:
		return "连接待确认"
	case b.loaded[s.ID]:
		return "共享 CLI"
	default:
		return "独立 CLI"
	}
}

func (b *bridge) unavailableMessage(s session) string {
	label := sessionLabel(s) + " · " + b.modeLabel(s) + "，本条未投递。"
	if b.loaded == nil || b.loaded[s.ID] {
		return label + "请用 /status 核对连接。"
	}
	for tid := range b.live {
		if b.loaded[tid] {
			return label + "用 /list 选择共享 CLI，或发送 /queue 文字。"
		}
	}
	return label + "本机没有共享会话。可发送 /queue 文字，或在电脑用 codex --remote unix:// 新开会话。"
}

// Caston：调用方持有桥接锁。暂停、换绑、终端退出或连接断开都使原请求编号失效。
func (b *bridge) detach() {
	if b.native != nil {
		b.native.cancel()
		b.native = nil
		for key, a := range b.actions {
			if a.group != nil {
				delete(b.actions, key)
			}
		}
	}
	b.nativeRetry = time.Time{}
}

func (b *bridge) syncNative(ctx context.Context) {
	s, ok := b.live[b.state.Thread]
	if !ok || !b.state.On || !b.recovery.notified.IsZero() {
		b.detach()
		return
	}
	if b.native != nil || time.Now().Before(b.nativeRetry) {
		return
	}
	subctx, cancel := context.WithCancel(ctx)
	sub := &subscription{thread: s.ID, ready: make(chan struct{}), cancel: cancel}
	b.native = sub
	go b.listenNative(subctx, sub)
}

func (b *bridge) listenNative(ctx context.Context, sub *subscription) {
	defer func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if sub.ws == nil {
			close(sub.ready)
		}
		if b.native == sub {
			for _, a := range b.actions {
				if a.group != nil {
					b.say("提问连接已断开，请在电脑核对回答。")
					break
				}
			}
			b.detach()
			b.nativeRetry = time.Now().Add(3 * time.Second)
		}
	}()
	setup, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	ws, err := codexCLI.Connect(setup)
	if err != nil {
		return
	}
	defer ws.Close()
	stop := context.AfterFunc(ctx, func() { ws.Close() })
	defer stop()
	// Caston：thread/resume 也能从磁盘加载历史。先用同一连接确认目标已经在此服务运行。
	var info codex.ThreadInfo
	if codex.Exchange(ws, 1, "thread/read", object{"threadId": sub.thread}, &info, nil) != nil || !info.Online(sub.thread) || ctx.Err() != nil {
		return
	}
	var pending []codex.Packet
	var joined codex.ThreadInfo
	if codex.Exchange(ws, 2, "thread/resume", object{"threadId": sub.thread, "excludeTurns": true}, &joined, func(p codex.Packet) { pending = append(pending, p) }) != nil || !joined.Online(sub.thread) {
		return
	}
	// Caston：绑定时可能已经在执行，查询当前轮次而不读取整段对话。
	var turn string
	if joined.Thread.Status.Type == "active" {
		var last struct{ Data []struct{ ID, Status string } }
		if codex.Exchange(ws, 3, "thread/turns/list", object{"threadId": sub.thread, "limit": 1, "itemsView": "notLoaded"}, &last, func(p codex.Packet) { pending = append(pending, p) }) != nil {
			return
		}
		if len(last.Data) > 0 && last.Data[0].Status == "inProgress" {
			turn = last.Data[0].ID
		}
	}
	ws.SetReadDeadline(time.Time{})
	b.mu.Lock()
	if b.native != sub {
		b.mu.Unlock()
		return
	}
	sub.ws = ws
	sub.turn = turn
	for _, p := range pending {
		b.nativeEvent(sub, p)
	}
	close(sub.ready)
	b.mu.Unlock()
	for {
		var msg codex.Packet
		if ws.ReadJSON(&msg) != nil {
			return
		}
		b.mu.Lock()
		b.nativeEvent(sub, msg)
		b.mu.Unlock()
	}
}

func (b *bridge) nativeEvent(sub *subscription, msg codex.Packet) {
	if b.native != sub || !b.state.On || b.state.Thread != sub.thread {
		return
	}
	switch msg.Method {
	case "turn/started", "turn/completed", "item/completed", "thread/closed", "item/tool/requestUserInput", "serverRequest/resolved":
	default:
		return
	}
	var p struct {
		ThreadID, TurnID, ItemID string
		Turn                     struct{ ID, Status string }
		Item                     struct {
			ID, Type, Delivery string
			Questions          []struct {
				Title   string
				Options []string
			}
		}
		RequestID json.RawMessage
		Questions []struct {
			ID, Question string
			IsSecret     bool
			Options      []struct{ Label string }
		}
	}
	if json.Unmarshal(msg.Params, &p) != nil || p.ThreadID != sub.thread {
		return
	}
	s, ok := b.live[sub.thread]
	if !ok {
		return
	}
	switch msg.Method {
	case "thread/closed":
		b.detach()
	case "turn/started":
		sub.turn = p.Turn.ID
	case "turn/completed":
		if sub.turn == p.Turn.ID {
			sub.turn = ""
		}
		b.dropQuestions(p.Turn.ID, p.Turn.Status == "interrupted")
	case "item/completed":
		// Caston：异步问题是带问题列表的助手消息。它没有 RPC 请求编号，可以跨轮次回答。
		if p.Item.Type != "agentMessage" || p.Item.Delivery != "async" || len(p.Item.Questions) == 0 || p.Item.ID == "" || p.TurnID == "" {
			return
		}
		for _, a := range b.actions {
			if a.group != nil && a.group.item == p.Item.ID {
				return
			}
		}
		g := &questionGroup{sub: sub, item: p.Item.ID}
		for i, q := range p.Item.Questions {
			if q.Title == "" {
				return
			}
			key, _ := json.Marshal([]any{"request_user_input_async", p.Item.ID, i})
			g.items = append(g.items, question{id: string(key), title: q.Title, options: q.Options})
		}
		b.showQuestions(s, p.TurnID, g)
	case "serverRequest/resolved":
		for key, a := range b.actions {
			if a.group != nil && len(p.RequestID) > 0 && string(a.group.request) == string(p.RequestID) {
				delete(b.actions, key)
			}
		}
	case "item/tool/requestUserInput":
		if len(msg.ID) == 0 || string(msg.ID) == "null" || p.ItemID == "" || p.TurnID == "" || len(p.Questions) == 0 || (sub.turn != "" && sub.turn != p.TurnID) {
			return
		}
		for _, a := range b.actions {
			if a.group != nil && (string(a.group.request) == string(msg.ID) || (a.turn == p.TurnID && a.group.item == p.ItemID)) {
				return
			}
		}
		g := &questionGroup{request: msg.ID, item: p.ItemID, sub: sub}
		seen := map[string]bool{}
		for _, q := range p.Questions {
			if q.IsSecret || q.Question == "" || q.ID == "" || seen[q.ID] {
				b.say("此组提问请在电脑上回答。")
				return
			}
			seen[q.ID] = true
			item := question{id: q.ID, title: q.Question}
			for _, opt := range q.Options {
				item.options = append(item.options, opt.Label)
			}
			g.items = append(g.items, item)
		}
		sub.turn = p.TurnID
		b.showQuestions(s, p.TurnID, g)
	}
}
