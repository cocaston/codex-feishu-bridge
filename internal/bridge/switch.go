// Caston · 飞书会话选择卡。每一行直接关联在线会话，手机端无需复制编号。

package bridge

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func sessionLabel(s session) string {
	name := filepath.Base(s.Cwd)
	if s.Name != "" {
		name += " · " + short(s.Name, 18)
	}
	return name + " [" + s.ID[max(0, len(s.ID)-8):] + "]"
}

const sessionsPerPage = 6

func (b *bridge) sessionMenu(query string) object {
	all := make([]session, 0, len(b.live))
	keyword := strings.ToLower(query)
	for _, s := range b.live {
		if keyword != "" && !strings.Contains(strings.ToLower(filepath.Base(s.Cwd)), keyword) && !strings.Contains(strings.ToLower(s.Name), keyword) && !strings.HasSuffix(s.ID, keyword) {
			continue
		}
		all = append(all, s)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Updated == all[j].Updated {
			return all[i].ID < all[j].ID
		}
		return all[i].Updated > all[j].Updated
	})
	var menu []string
	for _, s := range all {
		menu = append(menu, s.ID)
	}
	// Caston：保留编号命令；已发出的卡片各自保留当时的顺序，翻页不受其他列表影响。
	b.state.Menu = menu
	b.persist()
	return b.sessionPage(menu, 0, query)
}

func (b *bridge) sessionPage(menu []string, page int, query string) object {
	if len(menu) == 0 && query == "" {
		return card("在线会话", "没有在线主会话。请在电脑打开 Codex CLI。", nil)
	}
	pages := (len(menu) + sessionsPerPage - 1) / sessionsPerPage
	title := fmt.Sprintf("在线会话 · %d 个", len(menu))
	if query != "" {
		title += " · " + short(query, 18)
	}
	if pages > 1 {
		title += fmt.Sprintf(" · %d/%d", page+1, pages)
	}
	a := &action{kind: "switch", thread: b.state.Thread, menu: menu, page: page, body: query, until: time.Now().Add(time.Hour)}
	key := id()[:12]
	control := func(label, target string) object {
		a.buttons = append(a.buttons, button{label, target})
		return cardButton(label, fmt.Sprintf("%s:%d", key, len(a.buttons)-1))
	}
	var elements []object
	start := page * sessionsPerPage
	for i := start; i < min(len(menu), start+sessionsPerPage); i++ {
		s, ok := b.live[menu[i]]
		if !ok {
			return b.sessionMenu(query)
		}
		label := fmt.Sprintf("%d. %s · %s", i+1, sessionLabel(s), b.modeLabel(s))
		row := object{"tag": "div"}
		if s.ID == b.state.Thread {
			label += "（当前）"
		} else {
			row["extra"] = control("切换", s.ID)
		}
		row["text"] = plain(label)
		elements = append(elements, row)
	}
	if len(menu) == 0 {
		elements = append(elements, object{"tag": "div", "text": plain("没有匹配的在线会话。")})
	}
	var nav []object
	if page > 0 {
		nav = append(nav, control("上一页", "prev"))
	}
	if query != "" {
		nav = append(nav, control("全部会话", "all"))
	} else {
		nav = append(nav, control("刷新", "refresh"))
	}
	if page+1 < pages {
		nav = append(nav, control("下一页", "next"))
	}
	elements = append(elements, object{"tag": "action", "actions": nav})
	b.actions[key] = a
	return cardElements(title, elements)
}

func (b *bridge) selectSession(a *action, target string) (string, object) {
	switch target {
	case "refresh", "all":
		return "已刷新", b.sessionMenu("")
	case "prev", "next":
		page := a.page + 1
		if target == "prev" {
			page = a.page - 1
		}
		return "在线会话", b.sessionPage(a.menu, page, a.body)
	}
	// Caston：仅按原卡片绑定的完整 ID 切换，目标退出后不能把相同位置的新会话当成它。
	s, ok := b.live[target]
	if !ok {
		return "目标已离线，列表已刷新", b.sessionMenu(a.body)
	}
	b.change(s.ID, true, time.Now().UnixMilli())
	return "已切换到 " + short(sessionLabel(s), 32), b.sessionPage(a.menu, a.page, a.body)
}
