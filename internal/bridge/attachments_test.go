// Caston · 使用本地替身验证附件接口和会话隔离，不连接真实飞书。

package bridge

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"codex-feishu-bridge/internal/feishu"

	"github.com/gorilla/websocket"
)

type mediaRoundTrip func(*http.Request) (*http.Response, error)

func (f mediaRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func mediaBridge(t *testing.T, handler http.HandlerFunc) *bridge {
	t.Helper()
	b := recoveryBridge(t)
	b.live[originalID] = session{ID: originalID, Cwd: t.TempDir()}
	b.downloads = make(chan delivery, 4)
	b.uploads = make(chan uploadJob, 4)
	b.api = &feishu.Client{Owner: "owner", HTTP: &http.Client{Transport: mediaRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "open.feishu.cn" {
			t.Error("unexpected host")
		}
		w := httptest.NewRecorder()
		if req.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
			io.WriteString(w, `{"code":0,"tenant_access_token":"fixture","expire":7200}`)
		} else {
			if req.Header.Get("Authorization") != "Bearer fixture" {
				t.Error("missing auth")
			}
			handler(w, req)
		}
		return w.Result(), nil
	})}}
	t.Cleanup(b.cancelBatch)
	return b
}

func TestVoiceInput(t *testing.T) {
	b := mediaBridge(t, nil)
	b.state.On = false
	const voice = `{"file_key":"private","speech_to_text":"  检查一下测试  ","text":"不要重复提交"}`
	b.receive("wake", "audio", voice)
	b.receive("wake", "audio", voice)
	if !b.state.On || len(b.inputs) != 0 || len(b.out) != 1 || !strings.Contains((<-b.out).content, "已开启") {
		t.Fatal("first voice message should only wake the bridge")
	}
	for _, tc := range []struct{ mid, raw, want string }{
		{"voice", voice, "检查一下测试"},
		{"transcript", `{"transcript":" 继续 "}`, "继续"},
		{"text", `{"speech_to_text":"  ","text":" 继续 "}`, "继续"},
	} {
		b.receive(tc.mid, "audio", tc.raw)
		b.receive(tc.mid, "audio", tc.raw)
		if len(b.inputs) != 1 {
			t.Fatal("expected exactly one delivery per message", tc.mid)
		}
		if job := <-b.inputs; job.text != tc.want || job.s.ID != originalID || job.mode != "steer" {
			t.Fatal("incorrect voice delivery", tc.mid)
		}
	}
	for i, raw := range []string{`{"file_key":"private","duration":800}`, `{"speech_to_text":" "}`, `{"speech_to_text":123}`, `{`} {
		mid := fmt.Sprintf("missing%d", i)
		b.receive(mid, "audio", raw)
		b.receive(mid, "audio", raw)
		if len(b.out) != 1 || !strings.Contains((<-b.out).content, "语音转文字") {
			t.Fatal("missing speech-to-text guidance")
		}
	}
	if len(b.inputs) != 0 || len(b.downloads) != 0 || b.gathering != nil {
		t.Fatal("unexpected audio download or submission")
	}
}

// Caston：飞书也会把口述内容作为富文本发送，两个版本的正文和重复回调只能投递一次。
func TestVoicePost(t *testing.T) {
	b := mediaBridge(t, nil)
	const post = `{"title":"","content":[[{"tag":"text","text":"语音测试，只回复收到","style":[]}]],"content_v2":[[{"tag":"text","text":"语音测试，只回复收到"}]]}`
	b.receive("post", "post", post)
	b.receive("post", "post", post)
	if len(b.inputs) != 1 || (<-b.inputs).text != "语音测试，只回复收到" || len(b.downloads) != 0 {
		t.Fatal("expected a single speech-to-text message")
	}
}

func TestVoiceCaption(t *testing.T) {
	b := mediaBridge(t, nil)
	b.receive("image", "image", `{"image_key":"photo"}`)
	b.receive("voice", "audio", `{"speech_to_text":"看看截图"}`)
	if len(b.downloads) != 1 || len(b.inputs) != 0 {
		t.Fatal("caption must stay with its image")
	}
	if job := <-b.downloads; job.text != "看看截图" || len(job.batch.files) != 1 || job.batch.files[0].Kind != "image" {
		t.Fatal("unexpected caption or attachment")
	}
}

func TestReceiveBatch(t *testing.T) {
	b := mediaBridge(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/open-apis/im/v1/messages/om_1/resources/img_1?type=image":
			if r.Header.Get("Range") != "" {
				t.Error("image must be downloaded without Range")
			}
			w.Write([]byte("\x89PNG\r\n\x1a\n"))
		case "/open-apis/im/v1/messages/om_2/resources/file_2?type=file":
			io.WriteString(w, "demo log")
		default:
			t.Error("unexpected resource", r.URL.RequestURI())
		}
	})
	b.state.On = false
	b.receive("wake", "image", `{"image_key":"ignore"}`)
	if !b.state.On || b.gathering != nil || len(b.inputs) != 0 {
		t.Fatal("wake should ignore content")
	}
	b.receive("om_1", "post", `{"zh_cn":{"title":"诊断","content":[[{"tag":"text","text":"截图"},{"tag":"img","image_key":"img_1"}]]}}`)
	b.receive("om_2", "file", `{"file_name":"../../日志.txt","file_key":"file_2"}`)
	b.receive("om_3", "text", `{"text":"找出原因"}`)
	if len(b.downloads) != 1 || b.gathering != nil {
		t.Fatal("not grouped")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); b.receiveFiles(ctx) }()
	defer func() { cancel(); <-done }()
	select {
	case job := <-b.inputs:
		if len(job.images) != 1 || !strings.Contains(job.text, "诊断\n截图\n找出原因") || !strings.Contains(job.text, "日志.txt") || job.mode != "steer" || job.s.ID != originalID {
			t.Fatal("invalid delivery", job)
		}
		for _, name := range strings.Split(job.text, "\n") {
			if !filepath.IsAbs(name) {
				continue
			}
			if !strings.HasPrefix(name, path("attachments")+string(os.PathSeparator)) || strings.Contains(name, "../") {
				t.Fatal("unsafe filename")
			}
			if _, err := os.Stat(name); err != nil {
				t.Fatal(err)
			}
		}
		cleanAttachments(time.Now().Add(25 * time.Hour))
		if _, err := os.Stat(job.images[0]); !os.IsNotExist(err) {
			t.Fatal("attachment did not expire")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no download")
	}
}

// Caston：流式提供测试数据，避免在内存中构造接近 100 MB 的响应。
type zeroStream struct{}

func (zeroStream) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestIncomingImageLimits(t *testing.T) {
	for _, tc := range []struct {
		name  string
		kind  string
		sizes []int64
		ok    bool
	}{
		{"image below 100 MB", "image", []int64{99_999_999}, true},
		{"image at 100 MB", "image", []int64{100_000_000}, false},
		{"combined at 100 MB", "image", []int64{4096, 100_000_000 - 4096}, false},
		{"file above 30 MiB", "file", []int64{30<<20 + 1}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := mediaBridge(t, nil)

			b.api.HTTP.Transport = mediaRoundTrip(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":0,"tenant_access_token":"fixture","expire":7200}`))}, nil
				}
				if tc.kind == "image" && r.Header.Get("Range") != "" {
					t.Fatal("unexpected range for image")
				}
				i := 0
				if strings.HasSuffix(r.URL.Path, "/k1") {
					i = 1
				}
				size := tc.sizes[i]
				body := io.MultiReader(strings.NewReader("\x89PNG\r\n\x1a\n"), zeroStream{})
				return &http.Response{StatusCode: 200, ContentLength: size, Body: io.NopCloser(io.LimitReader(body, size))}, nil
			})
			job := delivery{batch: &attachmentBatch{}}
			for i := range tc.sizes {
				job.batch.files = append(job.batch.files, feishu.Resource{Message: "m", Key: fmt.Sprintf("k%d", i), Name: "image", Kind: tc.kind})
			}
			err := b.prepareAttachments(context.Background(), &job)
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected download result: %v", err)
			}
			if !tc.ok {
				if entries, err := os.ReadDir(path("attachments")); err != nil || len(entries) != 0 {
					t.Fatal("failed batch left files behind")
				}
				return
			}
			if len(job.images) != 1 {
				t.Fatal("large image missing from native input")
			}
			if st, err := os.Stat(job.images[0]); err != nil || st.Size() != tc.sizes[0] {
				t.Fatal("large image was truncated")
			}
		})
	}
}

func TestAttachmentCancellation(t *testing.T) {
	b := mediaBridge(t, nil)
	for _, cmd := range []string{"/cancel", "/stop"} {
		b.receive("m"+cmd, "image", `{"image_key":"x"}`)
		b.route(cmd)
		if b.gathering != nil || len(b.downloads) != 0 {
			t.Fatal("batch not cancelled")
		}
	}
	b.state.On = true
	b.receive("m", "file", `{"file_name":"note","file_key":"x"}`)
	b.change("other", true, 1)
	if b.gathering != nil {
		t.Fatal("stale pending files")
	}
}

func TestNativeImage(t *testing.T) {
	for _, busy := range []bool{true, false} {
		b := mediaBridge(t, nil)
		s := b.live[originalID]
		if busy {
			s.Turn = "active"
			b.live[s.ID] = s
		}
		var delivered atomic.Bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u := websocket.Upgrader{}
			c, err := u.Upgrade(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer c.Close()
			for {
				var req struct {
					ID     int
					Method string
					Params struct {
						ThreadID string
						Input    []struct{ Type, Path, Text string }
					}
				}
				if c.ReadJSON(&req) != nil {
					return
				}
				result := object{}
				switch req.Method {
				case "initialize":
				case "initialized":
					continue
				case "thread/read", "thread/resume":
					status := "idle"
					if busy {
						status = "active"
					}
					result["thread"] = object{"id": s.ID, "status": object{"type": status}}
				case "thread/turns/list":
					result["data"] = []object{{"id": "active", "status": "inProgress"}}
				case "turn/steer", "turn/start":
					if (req.Method == "turn/steer") != busy || req.Params.ThreadID != s.ID || len(req.Params.Input) != 2 || req.Params.Input[1].Type != "localImage" || req.Params.Input[1].Path != "image.png" {
						t.Error("wrong native input")
					}
					delivered.Store(true)
				default:
					t.Error("unexpected request", req.Method)
				}
				if c.WriteJSON(object{"id": req.ID, "result": result}) != nil {
					return
				}
			}
		}))
		t.Setenv("CODEX_FEISHU_REMOTE", "ws"+strings.TrimPrefix(server.URL, "http"))
		b.enqueue(s, "check", "steer", "image.png")
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		done := make(chan struct{})
		go func() { defer close(done); b.worker(ctx) }()
		for !delivered.Load() && ctx.Err() == nil {
			time.Sleep(time.Millisecond * 5)
		}
		cancel()
		<-done
		server.Close()
		if !delivered.Load() {
			t.Fatal("image missing")
		}
	}
}

func TestFailedBatch(t *testing.T) {
	b := mediaBridge(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "denied") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		io.WriteString(w, "first")
	})
	job := delivery{batch: &attachmentBatch{files: []feishu.Resource{{Message: "m", Key: "ok", Name: "a.log", Kind: "file"}, {Message: "m", Key: "denied", Name: "b.log", Kind: "file"}}}}
	if err := b.prepareAttachments(context.Background(), &job); err == nil {
		t.Fatal("partial delivery")
	}
	left, err := os.ReadDir(path("attachments"))
	if err != nil || len(left) != 0 {
		t.Fatal("incomplete batch retained")
	}
}

func TestSwitchDuringDownload(t *testing.T) {
	started := make(chan struct{})
	b := mediaBridge(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		w.WriteHeader(http.StatusRequestTimeout)
	})
	b.receive("m", "file", `{"file_name":"log","file_key":"key"}`)
	b.receive("m2", "text", `{"text":"check"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	stopped := make(chan struct{})
	go func() { defer close(stopped); b.receiveFiles(ctx) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("transfer not started")
	}
	b.mu.Lock()
	b.change("another", true, 1)
	b.mu.Unlock()
	cancel()
	<-stopped
	if len(b.inputs) != 0 || len(b.out) != 0 {
		t.Fatal("crossed session boundary")
	}
}
