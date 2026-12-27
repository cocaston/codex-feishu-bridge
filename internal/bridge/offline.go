// Caston · 只跟踪电脑上的在线会话，离线后由用户选择切换目标。

package bridge

import "time"

type recovery struct {
	last              session
	missing, notified time.Time
}

func endButtons() []button {
	return []button{{"切换会话", "/list"}, {"暂停通知", "/stop"}}
}

func (b *bridge) offlineCard(s session, title, body string) {
	if s.Cwd == "" {
		title += " · " + shortID(s.ID)
	} else {
		title += " · " + sessionLabel(s)
	}
	b.show(s, title, body, endButtons())
}

func shortID(id string) string { return id[max(0, len(id)-8):] }

func (b *bridge) sessionEnded(s session) {
	b.detach()
	if !b.recovery.notified.IsZero() {
		return
	}
	b.clearActions()
	b.recovery.notified = time.Now()
	body := s.Result
	if s.Turn != "" {
		body = "本轮完成情况未确认。" + s.Progress
	}
	b.report("end:"+s.ID+":"+id(), "会话结束 · "+sessionLabel(s), brief(body), true, &action{thread: s.ID, kind: "cmd", until: time.Now().Add(time.Hour), buttons: endButtons()})
}

// Caston：正常退出时钩子可能早于写锁释放。异常退出则等待连续离线，避免短暂重连重复提醒。
func (b *bridge) checkSession(previous session, now time.Time) {
	if !b.state.On || b.state.Thread == "" {
		return
	}
	r := &b.recovery
	if _, ok := b.live[b.state.Thread]; ok {
		if !r.missing.IsZero() || (!r.notified.IsZero() && now.Sub(r.notified) > 5*time.Second) {
			*r = recovery{}
		}
		return
	}
	if r.missing.IsZero() {
		r.missing = now
		r.last = previous
	}
	if previous.ID != "" && r.notified.IsZero() {
		b.clearActions()
	}
	if r.last.ID != "" && r.notified.IsZero() && now.Sub(r.missing) >= 3*time.Second {
		b.sessionEnded(r.last)
	}
}
