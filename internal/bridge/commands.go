// Caston · 解析手机指令并路由到当前绑定的会话。

package bridge

import (
	"strconv"
	"strings"
	"time"

	"codex-feishu-bridge/internal/codex"
)

func (b *bridge) list() {
	b.push("interactive", b.sessionMenu(""))
}

func (b *bridge) route(text string) {
	// Caston：只把单独输入的 switch 识别为选会话，保留以 switch 开头的普通对话。
	if strings.EqualFold(text, "switch") {
		text = "/switch"
	}
	now := time.Now().UnixMilli()
	if text == "/stop" || text == "/暂停" || text == "/off" {
		if b.state.On {
			b.change(b.state.Thread, false, now)
		}
		b.say("已暂停手机通知")
		return
	}
	// Caston：普通首条消息只唤醒。斜杠命令直接执行，只返回命令结果。
	if !b.state.On {
		b.change(b.state.Thread, true, now)
		if !strings.HasPrefix(text, "/") {
			b.say("已开启手机通知。Can I help you?")
			return
		}
	}

	cmd, arg, _ := strings.Cut(text, " ")
	arg = strings.TrimSpace(arg)
	switch cmd {
	case "/cancel":
		if b.gathering != nil {
			b.cancelBatch()
			b.say("已取消这批附件。")
			return
		}
		if b.cancelDownload != nil {
			b.cancelDownload()
			return
		}
		b.say("当前没有待取消的附件。")
		return
	case "/list", "/列表":
		b.list()
		return
	case "/switch", "/切换":
		if arg == "" {
			b.list()
			return
		}
		if i, e := strconv.Atoi(arg); len(arg) < 6 && e == nil && i > 0 && i <= len(b.state.Menu) {
			arg = b.state.Menu[i-1]
		}
		var match []session
		for tid, s := range b.live {
			if tid == arg || len(arg) == 8 && strings.HasSuffix(tid, arg) {
				match = append(match, s)
			}
		}
		if len(match) != 1 && !codex.ValidThreadID(arg) {
			b.push("interactive", b.sessionMenu(arg))
			return
		}
		if len(match) != 1 {
			b.say("会话不唯一或已离线，请重新 /list")
			return
		}
		b.change(match[0].ID, true, now)
		b.say("已绑定 " + sessionLabel(match[0]) + " · " + b.modeLabel(match[0]))
		return
	case "/", "/help", "/帮助":
		b.say("/switch 点选会话 · /switch 关键词 · /list · /current · /status\n/answer 题号 回答 · /sendfile 路径 · /queue 文字\n/cancel 取消附件 · /esc 中断 · /stop 暂停通知")
		return
	}
	s, ok := b.live[b.state.Thread]
	if !ok {
		if b.state.Thread == "" {
			b.say("尚未绑定，请用 /list 选择在线会话。")
			return
		}
		body := "本条未投递。请切换到在线会话后重新发送。"
		if cmd == "/status" || cmd == "/current" || cmd == "/状态" || cmd == "/当前" {
			body = "请切换到在线会话，或在电脑打开 Codex CLI。"
		}
		b.offlineCard(session{ID: b.state.Thread}, "原会话离线", body)
		return
	}
	switch cmd {
	case "/answer":
		key, answer, ok := strings.Cut(arg, " ")
		if !ok {
			b.say("用法 · /answer 题号 回答")
			return
		}
		b.replyQuestion(s, key, strings.TrimSpace(answer))
	case "/current", "/当前":
		b.say(sessionLabel(s) + " · " + b.modeLabel(s))
	case "/status", "/状态":
		go b.status(s, b.state.Changed)
	case "/sendfile":
		b.sendFile(s, arg)
	case "/queue":
		b.enqueue(s, arg, "queue")
	case "/esc":
		if arg != "" {
			b.say("请单独发送 /esc 中断当前轮次。")
			return
		}
		b.escape(s)
	case "/allow", "/deny", "/stop":
		b.say("请通过对应卡片操作。")
	default:
		if strings.HasPrefix(text, "/") {
			b.say("未知命令 · /help")
			return
		}
		if b.replyQuestion(s, "", text) {
			return
		}
		b.enqueue(s, text, "steer")
	}
}

// Caston：Esc 只对收到命令时的轮次生效，不确认、不重试，也不改绑。
func (b *bridge) escape(s session) {
	// Caston：首条 /esc 唤醒时订阅尚未就绪，只允许中断本机已经观测到的轮次。
	if b.native != nil && b.native.ws != nil {
		s.Turn = b.native.turn
	}
	if s.Turn == "" {
		b.say("当前没有运行中的任务。")
		return
	}
	go b.interruptTurn(s, b.state.Changed)
}
