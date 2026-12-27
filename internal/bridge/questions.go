// Caston · 按组收集答案，使用原问题标识回复。

package bridge

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

type question struct {
	id, title string
	options   []string
}

type questionGroup struct {
	sub     *subscription
	request json.RawMessage
	item    string
	items   []question
	sent    bool
	replies []string
}

func (b *bridge) questionCard(s session, a *action) object {
	g := a.group
	i := len(g.replies)
	q := g.items[i]
	title := "待确认 · " + sessionLabel(s)
	if len(g.items) > 1 {
		title = fmt.Sprintf("待确认 %d/%d · 答完一起提交 · %s", i+1, len(g.items), sessionLabel(s))
	}
	lines := []string{q.title}
	a.buttons = nil
	for j, opt := range q.options {
		lines = append(lines, fmt.Sprintf("%d. %s", j+1, opt))
		a.buttons = append(a.buttons, button{fmt.Sprintf("选 %d", j+1), opt})
	}
	if len(q.options) == 0 {
		lines = append(lines, "请直接回复文字。")
	}
	return b.actionCard(title, strings.Join(lines, "\n"), a)
}

// Caston：调用方持有桥接锁。每次翻题更换卡片索引，重复点击旧按钮不能替下一题作答。
func (b *bridge) answerQuestion(s session, key, answer string) (string, object) {
	a := b.actions[key]
	g := a.group
	i := len(g.replies)
	if g.sent || g.sub == nil || g.sub != b.native || (len(g.request) > 0 && g.sub.turn != a.turn) || g.sub.ws == nil {
		return "提问已失效或正在处理", nil
	}
	replies := append(g.replies, answer)
	if len(strings.Join(replies, ""))+len(g.items)-len(replies) > maxInputBytes {
		b.say("这组回答过长，请缩短当前答案。")
		return "未记录，请缩短答案", nil
	}
	if len(replies) < len(g.items) {
		g.replies = replies
		delete(b.actions, key)
		return fmt.Sprintf("已记录 %d/%d", i+1, len(g.items)), b.questionCard(s, a)
	}
	if len(g.request) == 0 {
		// Caston：保留 CLI 标准问题索引，让终端将回复显示在对应问题下。
		answers := make([]object, len(replies))
		for n, q := range g.items {
			answers[n] = object{"questionItemId": q.id, "question": q.title, "answer": replies[n]}
		}
		raw, _ := json.Marshal(answers)
		text := "<send_user_message_question_reply>\n" + string(raw) + "\n</send_user_message_question_reply>"
		if !b.submit(delivery{s: s, text: text, mode: "answer", tag: id(), epoch: b.state.Changed, sub: g.sub}) {
			return "未提交，请重试最后一题", nil
		}
		delete(b.actions, key)
		return "正在发送回答", card("回答已收齐", "正在发送给 Codex。", nil)
	}
	// Caston：所有答案通过原请求编号一次回复，绝不进入普通消息队列。
	answers := object{}
	for n, q := range g.items {
		answers[q.id] = object{"answers": []string{replies[n]}}
	}
	g.sent = true
	g.replies = nil
	ws := g.sub.ws
	ws.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
	if ws.WriteJSON(object{"id": g.request, "result": object{"answers": answers}}) != nil {
		delete(b.actions, key)
		g.sub.cancel()
		b.say("回答投递未确认，请到电脑核对。")
		return "回答未确认", card("回答未确认", "请到电脑核对。", nil)
	}
	// Caston：服务端也可能先收到电脑回复，只有 resolved 事件才能确认问题已结束。
	a.until = time.Now().Add(10 * time.Second)
	a.buttons = nil
	return "已发送，等待确认", card("回答已发送", "等待 Codex 确认。", nil)
}

// Caston：仅有一组待答时可直接回数字或文字；多组同时等答时必须明确目标。
func (b *bridge) replyQuestion(s session, key, text string) bool {
	if key == "" {
		var choices []string
		for code, a := range b.actions {
			if a.group == nil || a.group.sent || a.thread != s.ID || time.Now().After(a.until) {
				continue
			}
			key = code
			g := a.group
			choices = append(choices, "/answer "+code+" 回答 · "+short(g.items[len(g.replies)].title, 36))
		}
		if len(choices) == 0 {
			return false
		}
		if len(choices) > 1 {
			sort.Strings(choices)
			b.say("有多组提问，请点击卡片或指定问题回复。\n" + strings.Join(choices, "\n"))
			return true
		}
	}
	a := b.actions[key]
	if a == nil || a.group == nil || a.group.sent || a.thread != s.ID || time.Now().After(a.until) {
		b.say("问题已失效或不属于当前会话。")
		return true
	}
	if text == "" {
		b.say("请填写回答。")
		return true
	}
	if n, err := strconv.Atoi(text); err == nil && len(a.buttons) > 0 {
		if n < 1 || n > len(a.buttons) {
			b.say("选项无效")
			return true
		}
		text = a.buttons[n-1].command
	}
	_, update := b.answerQuestion(s, key, text)
	if update != nil && len(a.group.items) > 1 {
		b.push("interactive", update)
	}
	return true
}

func (b *bridge) showQuestions(s session, turn string, g *questionGroup) {
	a := &action{thread: s.ID, turn: turn, kind: "question", until: time.Now().Add(time.Hour), group: g}
	b.push("interactive", b.questionCard(s, a))
}

func (b *bridge) dropQuestions(turn string, aborted bool) {
	for key, a := range b.actions {
		if a.group != nil && a.turn == turn && (aborted || len(a.group.request) > 0) {
			delete(b.actions, key)
		}
	}
}
