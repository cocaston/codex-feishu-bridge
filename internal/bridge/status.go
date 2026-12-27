// Caston · 汇总会话、队列和额度用于状态卡片。

package bridge

import (
	"context"
	"fmt"
	"time"

	"codex-feishu-bridge/internal/codex"
)

func (b *bridge) status(s session, epoch int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var page queuePage
	b.mu.Lock()
	sub := b.native
	shared := sub != nil && sub.thread == s.ID && sub.ws != nil
	b.mu.Unlock()
	if !shared {
		var info codex.ThreadInfo
		shared = codexCLI.Call(ctx, "thread/read", object{"threadId": s.ID}, &info) == nil && info.Online(s.ID)
	}
	known := shared && codexCLI.Call(ctx, "thread/queue/list", object{"threadId": s.ID}, &page) == nil
	var extra string
	if shared {
		extra = codexCLI.Quota(ctx, s)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.state.On || b.state.Thread != s.ID || b.state.Changed != epoch {
		return
	}
	s, ok := b.live[s.ID]
	if !ok {
		b.say("终端已关闭 · /list 切换")
		return
	}
	if b.native != nil && b.native.ws != nil {
		shared = true
		s.Turn = b.native.turn
	}
	state := "空闲"
	if s.Turn != "" {
		state = "执行中"
		if s.Started > 0 {
			state += fmt.Sprintf(" · %d 分钟", max(int64(0), time.Now().Unix()-s.Started)/60)
		}
	}
	if !shared {
		state += " · 独立 CLI"
		if len(b.queued) > 0 {
			state += fmt.Sprintf(" · %d 条待确认", len(b.queued))
		}
	} else if !known {
		state += " · 队列未确认"
	} else if len(page.Data) > 0 {
		state += fmt.Sprintf(" · 排队 %d", len(page.Data))
		if page.NextCursor != nil {
			state += "+"
		}
	}
	if shared {
		state += " · 手机优先"
	}
	if extra != "" && shared {
		state += "\n" + extra
	}
	b.show(s, "状态 · "+sessionLabel(s), state, []button{{"刷新", "/status"}, {"切换", "/list"}, {"暂停通知", "/stop"}})
}
