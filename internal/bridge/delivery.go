// Caston · 手机输入的投递、原生追加和当前轮次中断。

package bridge

import (
	"context"
	"errors"
	"strings"
	"time"

	"codex-feishu-bridge/internal/codex"
	"codex-feishu-bridge/internal/service"
)

const prefix = "【飞书私聊·"

// Caston：让 Codex 在回答中声明要交付的原件，手机用户无需输入路径。
func mobilePrompt(marker, text string) string {
	return marker + "\n" + text + "\n\n【飞书交付】如本次需要交付图片或文件，请将成品保存在当前项目内，在最终回答末尾为每个成品单独写一行 [附件](项目内相对路径)。桥接器会自动发送原件。本轮工具生成的临时二维码可直接用 ![二维码](绝对路径) 交付。普通引用、敏感文件和无关文件不要标为附件。"
}

const maxInputBytes = 30000

type delivery struct {
	sub             *subscription
	s               session
	text, mode, tag string
	epoch           int64
	batch           *attachmentBatch
	images          []string
}

func (b *bridge) enqueue(s session, text, mode string, images ...string) bool {
	return b.submit(delivery{s: s, text: text, mode: mode, tag: id(), epoch: b.state.Changed, images: images})
}

func (b *bridge) submit(job delivery) bool {
	text := job.text
	if strings.TrimSpace(text) == "" || len(text) > maxInputBytes {
		b.say("请发送 1 至 30000 字节的文字。")
		return false
	}
	select {
	case b.inputs <- job:
		return true
	default:
		b.say("消息过多，本条未投递。")
		return false
	}
}

func (b *bridge) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-b.inputs:
			b.deliver(ctx, job)
		}
	}
}

func (b *bridge) current(job delivery) bool {
	return b.state.On && b.state.Thread == job.s.ID && b.state.Changed == job.epoch
}

func (b *bridge) deliver(ctx context.Context, job delivery) {
	b.mu.Lock()
	if !b.current(job) {
		b.mu.Unlock()
		return
	}
	if _, ok := b.live[job.s.ID]; !ok {
		b.say("目标终端已关闭，未投递。")
		b.mu.Unlock()
		return
	}
	b.syncNative(ctx)
	sub := b.native
	b.mu.Unlock()
	task, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	if sub != nil {
		select {
		case <-sub.ready:
		case <-task.Done():
			b.mu.Lock()
			b.sayFor(job, "连接超时，消息未投递。")
			b.mu.Unlock()
			return
		}
	}
	msg := mobilePrompt(prefix+job.tag[:12]+"】", job.text)
	if job.mode == "answer" {
		msg = job.text
	}
	input := []object{{"type": "text", "text": msg}}
	for _, file := range job.images {
		input = append(input, object{"type": "localImage", "path": file})
	}
	b.mu.Lock()
	s, ok := b.live[job.s.ID]
	if !b.current(job) || !ok {
		b.mu.Unlock()
		return
	}
	shared := sub != nil && sub == b.native && sub.ws != nil
	if shared {
		s.Turn = sub.turn
	}
	if job.mode == "answer" && (!shared || job.sub != sub) {
		b.say("答题连接已失效，请在电脑核对。")
		b.mu.Unlock()
		return
	}
	if job.mode != "queue" {
		if !shared {
			b.say(b.unavailableMessage(s))
			b.mu.Unlock()
			return
		}
		b.mu.Unlock()
		b.direct(task, job, sub, s.Turn, input)
		return
	}
	// Caston：只有 /queue 进入 Codex 队列，空闲时只核对并启动当前绑定刚投递的条目。
	if s.Turn == "" {
		if b.queued == nil {
			b.queued = make(map[string]time.Time)
		}
		b.queued[digest(msg)] = time.Now().Add(30 * time.Second)
	}
	b.mu.Unlock()
	var err error
	if shared {
		err = codexCLI.Call(task, "thread/queue/add", object{"threadId": s.ID, "clientUserMessageId": job.tag, "input": input}, nil)
	} else {
		cmd := service.Command(task, b.cfg.Codex, "queue", "--thread", s.ID, "--message", msg)
		cmd.Dir = s.Cwd
		err = cmd.Run()
	}
	if err != nil {
		b.mu.Lock()
		delete(b.queued, digest(msg))
		b.sayFor(job, "排队未确认，请检查原终端。")
		b.mu.Unlock()
	} else if s.Turn == "" {
		go b.checkQueued(ctx, job, msg)
	}
}

// Caston：普通输入与终端追加相同。由 Codex 在工具边界处理，不用 interrupt 代替 steer。
func (b *bridge) direct(ctx context.Context, job delivery, sub *subscription, turn string, input []object) {
	method := "turn/start"
	params := object{"threadId": job.s.ID, "clientUserMessageId": job.tag, "input": input}
	if turn != "" {
		method = "turn/steer"
		params["expectedTurnId"] = turn
	}
	ws, err := codexCLI.Connect(ctx)
	if err == nil {
		defer ws.Close()
		b.mu.Lock()
		valid := b.current(job) && b.native == sub && sub.turn == turn
		if valid && job.mode == "answer" {
			if b.replies == nil {
				b.replies = map[string]time.Time{}
			}
			b.replies[digest(job.s.ID+job.text)] = time.Now().Add(time.Minute)
		}
		b.mu.Unlock()
		if !valid {
			err = errors.New("目标轮次已变更")
		} else {
			err = codex.Exchange(ws, 1, method, params, nil, nil)
		}
	}
	if err != nil {
		b.mu.Lock()
		defer b.mu.Unlock()
		if errors.Is(err, codex.ErrUncertain) {
			b.sayFor(job, err.Error())
			return
		}
		b.sayFor(job, "本条未送达，未排队。请用 /status 核对当前会话。")
	}
}

func (b *bridge) sayFor(job delivery, msg string) {
	if b.state.On && b.state.Thread == job.s.ID && b.state.Changed == job.epoch {
		b.say(msg)
	}
}

func (b *bridge) interruptTurn(s session, epoch int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, err := codexCLI.Connect(ctx)
	if err == nil {
		defer ws.Close()
		b.mu.Lock()
		live, ok := b.live[s.ID]
		if b.native != nil && b.native.ws != nil {
			live.Turn = b.native.turn
		}
		valid := ok && b.state.On && b.state.Changed == epoch && b.state.Thread == s.ID && live.Turn == s.Turn
		b.mu.Unlock()
		if !valid {
			return
		}
		err = codex.Exchange(ws, 1, "turn/interrupt", object{"threadId": s.ID, "turnId": s.Turn}, nil, nil)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state.Thread != s.ID || !b.state.On || b.state.Changed != epoch {
		return
	}
	if err != nil {
		b.say("未能确认中断，请查看原终端。独立 CLI 请在电脑按 Esc。")
		return
	}
	// Caston：用 turn_aborted 的实际结果通知，避免重复回执。
}
