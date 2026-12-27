// Caston · 按时间顺序处理终端新增事件，并维护在线会话列表。

package bridge

import (
	"context"
	"encoding/json"
	"log"
	"sort"
	"strings"
	"time"

	"codex-feishu-bridge/internal/codex"
)

func (b *bridge) watch(ctx context.Context, since time.Time) {
	index := codex.Index{Home: codexCLI.Home}
	var refresh time.Time
	readers := map[string]*codex.Reader{}
	// Caston：原终端重新上线时，已读过的历史提问和桌面输入不能再次触发。
	readThrough := map[string]time.Time{}
	type incoming struct {
		s session
		r codex.Record
	}
	tick := time.NewTicker(800 * time.Millisecond)
	defer tick.Stop()
	for {
		active, err := index.Discover()
		if err != nil {
			log.Printf("会话索引读取失败 %v", err)
		} else {
			newSession := false
			pending := []incoming{}
			closed := map[string]session{}
			for tid, s := range active {
				if readers[tid] == nil || readers[tid].File != s.File {
					newSession = true
					readers[tid] = &codex.Reader{Session: s, ReopenedAfter: readThrough[tid]}
				}
			}
			for tid, r := range readers {
				from := since
				if at, ok := readThrough[tid]; ok {
					from = at
				}
				scanned := time.Now()
				events, e := r.Read(from, prefix)
				if e != nil {
					log.Printf("会话不可读 %s", tid)
				}
				for _, rec := range events {
					pending = append(pending, incoming{r.Session, rec})
				}
				if s, ok := active[tid]; ok {
					r.Name = s.Name
					r.Updated = s.Updated
					active[tid] = r.Session
				} else {
					closed[tid] = r.Session
					if e == nil {
						readThrough[tid] = scanned
					}
					delete(readers, tid)
				}
			}
			sort.SliceStable(pending, func(i, j int) bool { return pending[i].r.Timestamp.Before(pending[j].r.Timestamp) })
			// Caston：首次发现新终端时刷新目录；已有会话只在手机开启期间定期核对。查询不持有桥接锁。
			b.mu.Lock()
			if len(active) > 0 && (newSession || b.state.On && time.Now().After(refresh)) {
				b.mu.Unlock()
				query, cancel := context.WithTimeout(ctx, time.Second)
				loaded, loadErr := codexCLI.LoadedThreads(query)
				cancel()
				refresh = time.Now().Add(30 * time.Second)
				b.mu.Lock()
				if loadErr != nil && b.loaded != nil {
					log.Printf("共享会话列表暂不可用：%v", loadErr)
				}
				b.loaded = loaded
			}
			b.live = active
			// Caston：未绑定且有多个终端时由手机选择，不能根据最近写入时间猜测目标。
			if b.state.Thread == "" && len(active) == 1 {
				for tid := range active {
					b.state.Thread = tid
				}
				b.persist()
			}
			for _, event := range pending {
				b.observe(event.s, event.r)
			}
			b.checkSession(closed[b.state.Thread], time.Now())
			b.syncNative(ctx)
			b.expire()
			b.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (b *bridge) observe(s session, r codex.Record) {
	p := r.Payload
	if p.Role == "user" {
		text := p.Content[len(p.Content)-1].Text
		if strings.HasPrefix(text, prefix) {
			if b.state.Thread == s.ID {
				delete(b.queued, digest(text))
			}
			return
		}
		if strings.HasPrefix(text, "# AGENTS.md instructions") || strings.HasPrefix(text, "<environment_context>") || strings.HasPrefix(text, "<turn_aborted>") {
			return
		}
		b.desktop(s.ID, text, r.Timestamp.UnixMilli())
		return
	}
	if !b.state.On || b.state.Thread != s.ID || r.Timestamp.UnixMilli() < b.state.Changed {
		return
	}
	switch p.Type {
	case "task_complete":
		b.result(s, p.Turn, p.Last)
	case "turn_aborted":
		b.dropQuestions(p.Turn, true)
		b.say("本轮已中断 · " + sessionLabel(s))
	case "function_call":
		raw := p.Arguments
		var args string
		if json.Unmarshal(raw, &args) == nil {
			raw = []byte(args)
		}
		var q struct {
			Message   string
			Questions []json.RawMessage
		}
		if json.Unmarshal(raw, &q) != nil {
			return
		}
		if q.Message != "" {
			b.say(short(q.Message, 500))
			return
		}
		// Caston：JSONL 中没有原生请求编号，不能把选择拼成普通消息去排队。
		if len(q.Questions) > 0 && (b.native == nil || b.native.ws == nil) {
			b.say("当前终端有提问，请在电脑回答。手机答题需使用 codex --remote unix://。")
		}
	}
}
