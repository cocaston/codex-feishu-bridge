// Caston · 生成交互卡片，并核对一次性按钮与对应请求。

package bridge

import (
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"
)

type button struct{ label, command string }
type action struct {
	thread, turn, kind, body string
	until                    time.Time
	buttons                  []button
	menu                     []string
	page                     int
	images                   []string
	files                    map[int]string
	group                    *questionGroup
	answer                   chan string
	grant                    grant
	cancelled                <-chan struct{}
}

func (b *bridge) show(s session, title, body string, buttons []button) {
	b.render(title, body, &action{thread: s.ID, turn: s.Turn, kind: "cmd", buttons: buttons, until: time.Now().Add(time.Hour)})
}

func (b *bridge) render(title, body string, a *action) {
	b.push("interactive", b.actionCard(title, body, a))
}

func (b *bridge) actionCard(title, body string, a *action) object {
	code := id()[:12]
	b.actions[code] = a
	controls := make([]button, 0, len(a.buttons))
	for i, bt := range a.buttons {
		controls = append(controls, button{bt.label, fmt.Sprintf("%s:%d", code, i)})
	}
	return card(title, body, controls)
}

func (b *bridge) choose(code string) (string, object) {
	key, idx, _ := strings.Cut(code, ":")
	n, err := strconv.Atoi(idx)
	a := b.actions[key]
	if err != nil || !b.state.On || a == nil || a.thread != b.state.Thread || time.Now().After(a.until) || n < 0 || n >= len(a.buttons) {
		return "", nil
	}
	s := b.live[a.thread]
	bt := a.buttons[n]
	if a.kind == "switch" {
		delete(b.actions, key)
		return b.selectSession(a, bt.command)
	}
	if a.kind != "cmd" && s.ID == "" {
		return "", nil
	}
	result := "已处理 · " + bt.label
	switch a.kind {
	case "permission":
		if a.cancelled != nil {
			select {
			case <-a.cancelled:
				return "", nil
			default:
			}
		}
		if bt.command == "always" {
			delete(b.actions, key)
			key = id()[:12]
			b.actions[key] = a
			a.buttons = []button{{"确认永久允许", "confirm"}, {"拒绝", "deny"}}
			return "请核对权限范围", card("仅此项目和相同参数", a.body, []button{{"确认永久允许", key + ":0"}, {"拒绝", key + ":1"}})
		}
		if bt.command == "confirm" {
			if err := b.storeGrant(a.grant); err != nil {
				log.Print(err)
				return "保存失败，请在电脑确认", nil
			}
			result = "已永久允许完全相同的操作"
		}
		if bt.command == "deny" {
			a.answer <- "deny"
		} else {
			a.answer <- "allow"
		}
	case "question":
		return b.answerQuestion(s, key, bt.command)
	case "cmd":
		switch bt.command {
		case "sendfile":
			if s.ID == "" || a.files[n] == "" {
				return "", nil
			}
			b.sendFile(s, a.files[n])
			return "已请求发送文件", nil
		case "details":
			if sensitive.MatchString(a.body) {
				return "请在电脑查看完整回复", nil
			}
			b.say(short(a.body, 2500))
			return "已发送详情", nil
		case "continue":
			b.say("请直接发送下一条消息。")
		default:
			b.route(bt.command)
		}
	}
	delete(b.actions, key)
	return result, card("已处理", result, nil)
}

func plain(s string) object { return object{"tag": "plain_text", "content": s} }
func cardButton(label, code string) object {
	return object{"tag": "button", "text": plain(short(label, 22)), "value": object{"code": code}}
}

func card(title, body string, buttons []button) object {
	elements := []object{{"tag": "div", "text": plain(body)}}
	for len(buttons) > 0 {
		row := []object{}
		for _, bt := range buttons[:min(3, len(buttons))] {
			row = append(row, cardButton(bt.label, bt.command))
		}
		elements = append(elements, object{"tag": "action", "actions": row})
		buttons = buttons[len(row):]
	}
	return cardElements(title, elements)
}

func cardElements(title string, elements []object) object {
	return object{"config": object{"wide_screen_mode": true, "update_multi": true}, "header": object{"title": plain(short(title, 80))}, "elements": elements}
}
