// Caston · 管理绑定、暂停和过期状态，切换时作废旧请求。

package bridge

import (
	"strings"
	"time"
)

func (b *bridge) once(key string) bool {
	if _, ok := b.state.Seen[key]; ok {
		return false
	}
	b.state.Seen[key] = time.Now().Unix()
	b.persist()
	return true
}

func (b *bridge) expire() {
	now := time.Now()
	for k, until := range b.replies {
		if now.After(until) {
			delete(b.replies, k)
		}
	}
	for key, until := range b.queued {
		if now.After(until) {
			delete(b.queued, key)
		}
	}
	for k, t := range b.state.Seen {
		if now.Unix()-t > 604800 {
			delete(b.state.Seen, k)
		}
	}
	for k, a := range b.actions {
		if now.After(a.until) {
			if a.group != nil && a.group.sent {
				b.say("回答尚未确认，请在电脑核对。")
			}
			delete(b.actions, k)
		}
	}
}

func (b *bridge) clearActions() {
	// Caston：会话结束或切换目标时作废旧卡片和未决审批，避免旧会话的选择作用于当前项目。
	for _, a := range b.actions {
		if a.answer != nil {
			select {
			case a.answer <- "":
			default:
			}
		}
	}
	clear(b.actions)
}

func (b *bridge) change(tid string, on bool, stamp int64) {
	b.detach()
	b.clearActions()
	if b.cancelDownload != nil {
		b.cancelDownload()
	}
	if b.cancelUpload != nil {
		b.cancelUpload()
	}
	b.cancelBatch()
	clear(b.queued)
	b.recovery = recovery{}

	b.state.Pending = nil
	b.state.Recipient = b.recipient()
	b.state.Thread = tid
	b.state.On = on
	b.state.Changed = max(b.state.Changed+1, stamp)
	b.persist()
}

func (b *bridge) desktop(tid, text string, stamp int64) {
	if text == "" || strings.HasPrefix(text, prefix) || stamp <= b.state.Changed {
		return
	}
	// Caston：异步回答使用原生文本格式，仅跳过本机刚提交的准确内容。
	if strings.HasPrefix(text, "<send_user_message_question_reply>") && time.Now().Before(b.replies[digest(tid+text)]) {
		return
	}
	was := b.state.On
	b.change(tid, false, stamp)
	if was {
		b.say("已暂停手机通知")
	}
}
