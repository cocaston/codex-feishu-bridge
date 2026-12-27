// Caston · 桥接器持有会话状态，协调订阅、投递、审批和文件传输。

// Package bridge 协调手机与电脑之间的会话绑定、消息投递和交互请求。
package bridge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"time"

	"codex-feishu-bridge/internal/codex"
	"codex-feishu-bridge/internal/feishu"

	"github.com/gofrs/flock"
)

type object = map[string]any
type session = codex.Session

type bridge struct {
	mu             sync.Mutex
	cfg            config
	state          state
	live           map[string]session
	loaded         map[string]bool
	recovery       recovery
	actions        map[string]*action
	out            chan outbound
	inputs         chan delivery
	uploads        chan uploadJob
	cancelUpload   context.CancelFunc
	cancelDownload context.CancelFunc
	downloads      chan delivery
	gathering      *attachmentBatch
	queued         map[string]time.Time
	replies        map[string]time.Time
	native         *subscription
	nativeRetry    time.Time
	api            *feishu.Client
}

func newBridge() (*bridge, error) {
	b := &bridge{
		live: map[string]session{}, actions: map[string]*action{},
		out: make(chan outbound, 256), inputs: make(chan delivery, 128),
		uploads: make(chan uploadJob, 16), downloads: make(chan delivery, 16),
	}
	if err := readJSON(path("config.json"), &b.cfg); err != nil {
		return nil, fmt.Errorf("请先执行 setup，%w", err)
	}
	if b.cfg.Owner == "" || b.cfg.Secret == "" || b.cfg.AppID == "" {
		return nil, errors.New("未绑定飞书应用与本人 open_id")
	}
	if b.cfg.Codex == "" {
		b.cfg.Codex = "codex"
	}
	if err := readJSON(path("state.json"), &b.state); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if b.state.Seen == nil {
		b.state.Seen = map[string]int64{}
	}
	if b.state.Recipient != "" && b.state.Recipient != b.recipient() {
		b.state = state{Seen: map[string]int64{}}
		b.persist()
	}
	b.api = &feishu.Client{AppID: b.cfg.AppID, Secret: b.cfg.Secret, Owner: b.cfg.Owner, Chat: b.cfg.Chat}
	return b, nil
}

func serve(ctx context.Context) error {
	lock := flock.New(path("service.lock"))
	ok, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("已有桥接服务正在运行")
	}
	defer lock.Unlock()
	b, err := newBridge()
	if err != nil {
		return err
	}
	if _, err = exec.LookPath(b.cfg.Codex); err != nil {
		return err
	}
	since := time.Now()
	b.catchUp()
	b.retryReports(time.Now())
	if err = b.startHooks(ctx); err != nil {
		return err
	}
	go b.sender(ctx)
	go b.transferFiles(ctx)
	go b.receiveFiles(ctx)
	go b.worker(ctx)
	go b.watch(ctx, since)
	return b.api.Connect(ctx, func(mid, kind, raw string) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.receive(mid, kind, raw)
	}, func(code string) (string, object) {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.choose(code)
	})
}
