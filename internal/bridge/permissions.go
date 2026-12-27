// Caston · PermissionRequest 审批与精确授权的存取和撤销。

package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type grant struct{ Key, Tool, Project, Description string }

func (b *bridge) storeGrant(g grant) error {
	if len(g.Key) != 64 {
		return errors.New("无效授权")
	}
	dir := path("grants")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return saveJSON(filepath.Join(dir, g.Key+".json"), g)
}

func manageGrants() error {
	files, err := filepath.Glob(path("grants/*.json"))
	if err != nil {
		return err
	}
	sort.Strings(files)
	var matches []string
	for _, file := range files {
		var g grant
		if err := readJSON(file, &g); err != nil {
			return err
		}
		if os.Args[1] == "grants" {
			fmt.Printf("%.12s  %s  %s  %s\n", g.Key, g.Project, g.Tool, g.Description)
		} else if len(os.Args) == 3 && len(os.Args[2]) >= 12 && strings.HasPrefix(g.Key, os.Args[2]) {
			matches = append(matches, file)
		}
	}
	if os.Args[1] == "grants" {
		return nil
	}
	if len(matches) != 1 {
		return errors.New("请从 grants 复制唯一的授权 ID")
	}
	return os.Remove(matches[0])
}

func (b *bridge) permission(ctx context.Context, h hook, s session) string {
	// Caston：只认项目、工具、完整输入和飞书身份的精确匹配，保留数字精度。请求过长或敏感时转电脑处理。
	dec := json.NewDecoder(bytes.NewReader(h.Input))
	dec.UseNumber()
	var input any
	if h.Tool == "" || dec.Decode(&input) != nil || input == nil {
		return ""
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return ""
	}
	project, err := filepath.EvalSymlinks(h.Cwd)
	if err != nil || !filepath.IsAbs(project) {
		return ""
	}
	full := project + "\n" + h.Tool + "\n" + string(raw)
	if len([]rune(full)) > 700 || sensitive.MatchString(full) || strings.ContainsAny(project+h.Tool, "\r\n") {
		b.say("权限请求 · 请到电脑核对完整操作。")
		return ""
	}
	g := grant{digest(b.cfg.AppID + "\x00" + b.cfg.Owner + "\x00" + full), h.Tool, project, short(string(raw), 110)}
	var stored grant
	if readJSON(path("grants/"+g.Key+".json"), &stored) == nil && stored == g {
		return "allow"
	}
	a := &action{thread: h.Thread, turn: h.Turn, body: full, kind: "permission", until: time.Now().Add(90 * time.Second),
		grant: g, cancelled: ctx.Done(), answer: make(chan string, 1), buttons: []button{{"允许本次", "once"}, {"永久允许", "always"}, {"拒绝", "deny"}}}
	b.render("权限请求 · 90 秒内有效", full, a)
	// Caston：等待选择期间其他手机命令照常执行，暂停、切换、过期或钩子断开均不能授权。
	b.mu.Unlock()
	var answer string
	select {
	case answer = <-a.answer:
	case <-ctx.Done():
	case <-time.After(time.Until(a.until)):
	}
	b.mu.Lock()
	for key, v := range b.actions {
		if v == a {
			delete(b.actions, key)
		}
	}
	if ctx.Err() != nil || time.Now().After(a.until) || !b.state.On || b.state.Thread != h.Thread {
		return ""
	}
	return answer
}
