// Caston · 结果摘要、投递去重与重启补发。

package bridge

import (
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"codex-feishu-bridge/internal/codex"
)

var sensitive = regexp.MustCompile(`(?i)password|secret|token[=: ]|api[_-]?key|bearer\s|sk-[\w-]+|私钥|密码|密钥|[\x{202a}-\x{202e}\x{2066}-\x{2069}]`)

func short(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return string(r)
}

func brief(answer string) string {
	var lines []string
	fenced := false
	for _, s := range strings.Split(answer, "\n") {
		line := strings.TrimSpace(s)
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced || line == "" || strings.HasPrefix(s, "    ") || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "|") || sensitive.MatchString(line) {
			continue
		}
		lines = append(lines, short(strings.ReplaceAll(line, "**", ""), 140))
		if len(lines) == 2 {
			break
		}
	}
	if len(lines) == 0 {
		return "请到电脑查看完整结果。"
	}
	return strings.Join(lines, "\n")
}

func (b *bridge) result(s session, turn, answer string) {
	b.publishResult(s, turn, answer, true)
}

func (b *bridge) publishResult(s session, turn, answer string, live bool) {
	if !b.state.On || b.state.Thread != s.ID {
		return
	}
	if turn == "" {
		turn = digest(answer)
	}
	a := &action{thread: s.ID, kind: "cmd", body: answer, until: time.Now().Add(time.Hour), buttons: []button{{"查看详情", "details"}, {"继续对话", "continue"}}}
	var files []uploadJob
	var skipped int
	if live {
		files, skipped = a.addFiles(s, answer)
	}
	// Caston：Stop 和会话监视器可能同时收到同一结果，只有首次入队的结果可以触发附件发送。
	if !b.report("done:"+s.ID+":"+turn, "本轮结果 · "+sessionLabel(s), brief(answer), false, a) {
		return
	}
	for _, job := range files {
		job.epoch = b.state.Changed
		select {
		case b.uploads <- job:
		default:
			skipped++
		}
	}
	if skipped > 0 {
		b.say(fmt.Sprintf("%d 个附件未发送，请检查项目路径、大小、权限或发送队列。", skipped))
	}
}

type report struct {
	Event, Key, Title, Body string
	Ended                   bool
	queued                  bool
	next                    time.Time
}

func (b *bridge) recipient() string {
	return digest(b.cfg.AppID + "\x00" + b.cfg.Owner + "\x00" + b.cfg.Chat)
}

func (b *bridge) report(event, title, body string, ended bool, a *action) bool {
	if !b.state.On || b.state.Thread != a.thread {
		return false
	}
	if _, ok := b.state.Seen[event]; ok {
		return false
	}
	for _, r := range b.state.Pending {
		if r.Event == event {
			return false
		}
	}
	r := &report{Event: event, Key: id(), Title: title, Body: body, Ended: ended}
	b.state.Pending = append(b.state.Pending, r)
	b.state.Recipient = b.recipient()
	b.persist()
	b.queueReport(r, a)
	return true
}

func (b *bridge) queueReport(r *report, a *action) {
	if a == nil {
		a = &action{thread: b.state.Thread, kind: "cmd", until: time.Now().Add(time.Hour)}
		if r.Ended {
			a.buttons = endButtons()
		} else {
			a.buttons = []button{{"当前状态", "/status"}}
		}
	}
	raw, err := json.Marshal(b.actionCard(r.Title, r.Body, a))
	if err != nil {
		log.Print(err)
		return
	}
	select {
	case b.out <- outbound{b.state.Changed, string(raw), "interactive", r.Key}:
		r.queued = true
	default:
		log.Print("结果等待发送队列释放")
	}
}

func (b *bridge) retryReports(now time.Time) {
	if !b.state.On || b.state.Recipient != b.recipient() {
		return
	}
	for _, r := range b.state.Pending {
		if len(b.out) >= cap(b.out)/2 {
			return
		}
		if !r.queued && !now.Before(r.next) {
			b.queueReport(r, nil)
		}
	}
}

func (b *bridge) sent(msg outbound, success bool) {
	for i, r := range b.state.Pending {
		if r.Key != msg.key {
			continue
		}
		if !success {
			r.queued = false
			r.next = time.Now().Add(time.Minute)
			return
		}
		b.state.Seen[r.Event] = time.Now().Unix()
		b.state.Pending = append(b.state.Pending[:i], b.state.Pending[i+1:]...)
		b.persist()
		return
	}
}

// Caston：仅检查同一收件人、同一次绑定的已完成轮次，停机期间的提问和指令不重放。
func (b *bridge) catchUp() {
	if !b.state.On || b.state.Thread == "" || b.state.Recipient != b.recipient() {
		return
	}
	s, err := codexCLI.LookupSession(b.state.Thread)
	if err != nil {
		log.Print("补发会话不可用：", err)
		return
	}
	from := time.UnixMilli(b.state.Changed)
	if limit := time.Now().Add(-7 * 24 * time.Hour); from.Before(limit) {
		from = limit
	}
	reader := codex.Reader{Session: s}
	events, err := reader.Read(from, prefix)
	if err != nil {
		log.Print("补发记录读取失败：", err)
		return
	}
	for _, rec := range events {
		if rec.Payload.Role == "user" {
			b.observe(s, rec)
		}
	}
	if !b.state.On {
		return
	}
	for _, rec := range events {
		if rec.Payload.Type == "task_complete" && rec.Payload.Last != "" {
			// Caston：重启补发仅恢复摘要，历史链接可能已经指向不同内容。
			b.publishResult(s, rec.Payload.Turn, rec.Payload.Last, false)
		}
	}
}
