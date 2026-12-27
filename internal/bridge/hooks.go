// Caston · 接收 Codex 的本机回环请求并分发钩子事件。

package bridge

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"codex-feishu-bridge/internal/codex"
)

type hook struct {
	Kind       string          `json:"hook_event_name"`
	Thread     string          `json:"session_id"`
	Turn       string          `json:"turn_id"`
	Cwd        string          `json:"cwd"`
	Prompt     string          `json:"prompt"`
	Transcript string          `json:"transcript_path"`
	Answer     string          `json:"last_assistant_message"`
	Agent      string          `json:"agent_id"`
	AgentType  string          `json:"agent_type"`
	Tool       string          `json:"tool_name"`
	Input      json.RawMessage `json:"tool_input"`
}

type endpoint struct{ URL, Secret string }

func (b *bridge) handle(ctx context.Context, h hook) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if h.Agent != "" || h.AgentType != "" || h.Thread == "" {
		return ""
	}
	s, ok := b.live[h.Thread]
	if !ok {
		if h.Kind != "SessionEnd" && h.Kind != "UserPromptSubmit" {
			return ""
		}
		if h.Transcript == "" {
			return ""
		}
		s = session{ID: h.Thread, File: h.Transcript}
		if !codex.ValidThreadID(h.Thread) || !s.ReadHeader() {
			return ""
		}
	}
	if h.Kind == "UserPromptSubmit" {
		b.desktop(s.ID, h.Prompt, time.Now().UnixMilli())
		return ""
	}
	if !b.state.On || b.state.Thread != s.ID {
		return ""
	}
	switch h.Kind {
	case "PermissionRequest":
		return b.permission(ctx, h, s)
	case "Stop":
		if h.Answer != "" {
			if h.Turn == "" {
				h.Turn = s.Turn
				if h.Turn == "" && s.Result == h.Answer {
					h.Turn = s.ResultTurn
				}
			}
			b.result(s, h.Turn, h.Answer)
		}
	case "SessionEnd", "PreCompact":
		if s.Result == "" && s.Progress == "" {
			r := codex.Reader{Session: s}
			_, _ = r.Read(time.Now(), prefix)
			s = r.Session
		}
		if h.Kind == "SessionEnd" {
			b.sessionEnded(s)
			return ""
		}
		title, body := "即将压缩上下文", s.Result
		if s.Turn != "" {
			body = "执行中 · " + s.Progress
		}
		b.show(s, title+" · "+sessionLabel(s), brief(body), nil)
	}
	return ""
}

func (b *bridge) startHooks(ctx context.Context) error {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	ep := endpoint{"http://" + l.Addr().String() + "/event", id() + id()}
	if err := saveJSON(path("endpoint.json"), ep); err != nil {
		l.Close()
		return err
	}
	server := &http.Server{ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 8 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/event" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+ep.Secret)) != 1 {
			w.WriteHeader(403)
			return
		}
		var h hook
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&h) != nil {
			w.WriteHeader(400)
			return
		}
		answer := b.handle(r.Context(), h)
		if answer == "allow" || answer == "deny" {
			json.NewEncoder(w).Encode(object{"hookSpecificOutput": object{"hookEventName": "PermissionRequest", "decision": object{"behavior": answer}}})
		}
	})}
	go func() { <-ctx.Done(); server.Close() }()
	go server.Serve(l)
	return nil
}

func hookClient() error {
	var ep endpoint
	if readJSON(path("endpoint.json"), &ep) != nil || !strings.HasPrefix(ep.URL, "http://127.0.0.1:") {
		return nil
	}
	req, err := http.NewRequest("POST", ep.URL, io.LimitReader(os.Stdin, 4<<20))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+ep.Secret)
	c := http.Client{Timeout: 100 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode == 200 {
		_, err = io.Copy(os.Stdout, res.Body)
	}
	return err
}
