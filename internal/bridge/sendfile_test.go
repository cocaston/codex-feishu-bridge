// Caston · 自动交付只针对绑定会话的实时结果，重放和普通引用不发送。

package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDeliverResults(t *testing.T) {
	b := mediaBridge(t, func(w http.ResponseWriter, r *http.Request) {
		kind := strings.TrimSuffix(filepath.Base(r.URL.Path), "s")
		if kind != "file" && kind != "image" {
			t.Error("bad upload type", kind)
		}
		fmt.Fprintf(w, `{"code":0,"data":{"%s_key":"ok"}}`, kind)
	})
	s := b.live[originalID]
	s.Started = time.Now().Unix() - 2
	if runtime.GOOS == "windows" {
		s.Cwd = `\\?\` + s.Cwd
	}
	b.live[s.ID] = s
	if err := os.WriteFile(filepath.Join(s.Cwd, "报告 a.pdf"), []byte("pdf"), 0600); err != nil {
		t.Fatal(err)
	}
	temp := t.TempDir()
	qr := filepath.Join(temp, "qr.png")
	if err := os.WriteFile(qr, []byte("\x89PNG\r\n\x1a\n"), 0600); err != nil {
		t.Fatal(err)
	}
	answer := "请扫码\n![登录二维码](" + filepath.ToSlash(qr) + ")\n[附件](报告%20a.pdf)\n[报告](报告 a.pdf)"
	b.result(s, "turn", answer)
	b.result(s, "turn", answer)
	if len(b.uploads) != 2 || len(b.out) != 1 {
		t.Fatalf("jobs=%d messages=%d", len(b.uploads), len(b.out))
	}
	b.sent(<-b.out, true)
	b.result(s, "turn", answer)
	if len(b.uploads) != 2 {
		t.Fatal("duplicate after acknowledgment")
	}
	delete(b.live, s.ID)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); b.transferFiles(ctx) }()
	defer func() { cancel(); <-done }()
	for _, kind := range []string{"image", "file"} {
		select {
		case m := <-b.out:
			if m.kind != kind {
				t.Fatal(m.kind, m.content)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("automatic delivery missing", kind)
		}
	}
}

func TestDeliveryGuards(t *testing.T) {
	b := mediaBridge(t, func(w http.ResponseWriter, r *http.Request) { t.Error("must not upload"); io.WriteString(w, "{}") })
	s := b.live[originalID]
	s.Started = time.Now().Unix() - 1
	name := filepath.Join(s.Cwd, "doc.txt")
	if err := os.WriteFile(name, []byte("doc"), 0600); err != nil {
		t.Fatal(err)
	}
	raw := "[附件](doc.txt)"
	b.publishResult(s, "history", raw, false)
	b.state.On = false
	b.result(s, "off", raw)
	b.state.On = true
	b.state.Thread = "other"
	b.result(s, "other", raw)
	b.state.Thread = s.ID
	b.result(s, "example", "> "+raw+"\n~~~\n"+raw+"\n~~~\n`"+raw+"`")
	if len(b.uploads) != 0 {
		t.Fatal("unexpected delivery")
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(name, old, old); err != nil {
		t.Fatal(err)
	}
	b.result(s, "ref", "[参考](doc.txt)")
	if len(b.uploads) != 0 {
		t.Fatal("old reference shared")
	}
	b.result(s, "explicit", raw)
	if len(b.uploads) != 1 {
		t.Fatal("explicit file missing")
	}
	job := <-b.uploads
	if err := os.WriteFile(name, []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.uploadFile(context.Background(), job); err == nil {
		t.Fatal("changed file shared")
	}
	temp := filepath.Join(t.TempDir(), "not.png")
	if err := os.WriteFile(temp, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	b.result(s, "fake", "![qr]("+temp+")")
	if len(b.uploads) != 1 {
		t.Fatal("expected upload check")
	}
	if _, _, err := b.uploadFile(context.Background(), <-b.uploads); err == nil {
		t.Fatal("temporary text uploaded")
	}
	if err := os.Chtimes(temp, old, old); err != nil {
		t.Fatal(err)
	}
	b.result(s, "oldqr", "![qr]("+temp+")")
	if len(b.uploads) != 0 {
		t.Fatal("stale qr")
	}
}

func TestSendProjectFile(t *testing.T) {
	for _, kind := range []string{"file", "image"} {
		t.Run(kind, func(t *testing.T) {
			data := []byte("report")
			if kind == "image" {
				data = []byte("\x89PNG\r\n\x1a\n")
			}
			var delivered bool
			b := mediaBridge(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/open-apis/im/v1/" + kind + "s":
					if err := r.ParseMultipartForm(1024); err != nil {
						t.Error(err)
						return
					}
					f, header, err := r.FormFile(kind)
					if err != nil {
						t.Error(err)
						return
					}
					defer f.Close()
					buf, _ := io.ReadAll(f)
					if !bytes.Equal(buf, data) || header.Filename != "测试 report" {
						t.Error("wrong bytes")
					}
					if kind == "file" && (r.FormValue("file_name") != header.Filename || r.FormValue("file_type") != "stream") {
						t.Error("bad document metadata")
					}
					if kind == "image" && r.FormValue("image_type") != "message" {
						t.Error("bad image metadata")
					}
					fmt.Fprintf(w, `{"code":0,"data":{"%s_key":"resource"}}`, kind)
				case "/open-apis/im/v1/messages":
					var body object
					if json.NewDecoder(r.Body).Decode(&body) != nil || body["receive_id"] != "owner" || body["msg_type"] != kind || body["content"] != fmt.Sprintf(`{"%s_key":"resource"}`, kind) {
						t.Error("wrong receiver or message")
					}
					delivered = true
					io.WriteString(w, `{"code":0}`)
				default:
					t.Error("wrong endpoint")
				}
			})
			s := b.live[originalID]
			dest := filepath.Join(s.Cwd, "测试 report")
			if err := os.WriteFile(dest, data, 0600); err != nil {
				t.Fatal(err)
			}
			b.route("/sendfile 测试 report")
			if len(b.uploads) != 1 {
				t.Fatal("command missing")
			}
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { defer close(done); b.transferFiles(ctx) }()
			defer func() { cancel(); <-done }()
			select {
			case m := <-b.out:
				if m.kind != kind {
					t.Fatal("unexpected response", m)
				}
				if err := b.api.Send(m.kind, m.content, m.key); err != nil || !delivered {
					t.Fatal("failed send", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("no result")
			}
			cancel()
			<-done
			b.mu.Lock()
			b.result(s, "one", "[report](测试%20report)")
			for code, a := range b.actions {
				if len(a.files) > 0 {
					b.choose(code + ":2")
					break
				}
			}
			b.mu.Unlock()
			if len(b.uploads) != 1 || (<-b.uploads).name != dest {
				t.Fatal("missing result card")
			}
		})
	}
}

func TestSendBoundaries(t *testing.T) {
	cwd := t.TempDir()
	for _, name := range []string{".env", "credentials.json", "id_rsa", "key.pem", "auth.json", "api_key.txt"} {
		if err := os.WriteFile(filepath.Join(cwd, name), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := projectFile(cwd, name); err == nil {
			t.Fatal(name)
		}
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := projectFile(cwd, outside); err == nil {
		t.Fatal("outside")
	}
	if os.Symlink(outside, filepath.Join(cwd, "link")) == nil {
		if _, _, err := projectFile(cwd, "link"); err == nil {
			t.Fatal("symlink")
		}
	}
}
