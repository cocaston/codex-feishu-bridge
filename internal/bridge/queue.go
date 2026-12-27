// Caston · 检查显式排队消息是否需要启动，避免重试时重复执行。

package bridge

import (
	"context"
	"strings"
	"time"
)

type queuePage struct {
	Data []struct {
		ID    string
		Input []struct{ Type, Text, Path string }
	}
	NextCursor *string
}

// Caston：中断后，Codex 可能只保存队列而不自动开始下一轮。按原队列 ID 启动，不重复提交正文。
func (b *bridge) checkQueued(ctx context.Context, job delivery, msg string) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(1500 * time.Millisecond):
	}
	task, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	notice := b.startQueued(task, job, msg)
	if notice != "" {
		b.mu.Lock()
		b.sayFor(job, notice)
		b.mu.Unlock()
	}
}

func (b *bridge) startQueued(ctx context.Context, job delivery, msg string) string {
	const waiting = "消息已排队，尚未确认开始。请查看 /status 或原终端，无需重发。"
	params := object{"threadId": job.s.ID}
	var queue queuePage
	if err := codexCLI.Call(ctx, "thread/queue/list", params, &queue); err != nil {
		// Caston：CLI 没有队列查询命令，只接受同一会话 JSONL 中出现的投递凭据。
		b.mu.Lock()
		_, pending := b.queued[digest(msg)]
		b.mu.Unlock()
		if pending {
			return waiting
		}
		return ""
	}
	if len(queue.Data) == 0 {
		return ""
	}
	// Caston：启动第一条后 Codex 会继续消费后续队列，因此所有条目都须属于本次绑定。
	b.mu.Lock()
	owned := queue.NextCursor == nil
	found := false
	for _, entry := range queue.Data {
		if entry.ID == "" || len(entry.Input) == 0 {
			owned = false
			continue
		}
		text := entry.Input[0].Text
		for _, extra := range entry.Input[1:] {
			if extra.Type != "localImage" || extra.Path == "" || !strings.Contains("\n"+text+"\n", "\n"+extra.Path+"\n") {
				owned = false
			}
		}
		if text == msg {
			found = true
		}
		if !time.Now().Before(b.queued[digest(text)]) {
			owned = false
		}
	}
	b.mu.Unlock()
	if !found && queue.NextCursor == nil {
		return ""
	}
	if !owned {
		return "队列里还有较早或其他来源的消息，未自动启动。请在原终端确认队列，无需重发。"
	}
	item := queue.Data[0]
	if item.Input[0].Text != msg {
		return ""
	}
	var info struct {
		Thread struct{ Status struct{ Type string } }
	}
	if err := codexCLI.Call(ctx, "thread/read", params, &info); err != nil {
		return waiting
	}
	if info.Thread.Status.Type == "active" {
		return ""
	}
	if info.Thread.Status.Type != "idle" {
		return waiting
	}
	b.mu.Lock()
	latest, ok := b.live[job.s.ID]
	valid := ok && latest.Turn == "" && time.Now().Before(b.queued[digest(msg)]) && b.state.On && b.state.Thread == job.s.ID && b.state.Changed == job.epoch
	b.mu.Unlock()
	if !valid {
		return ""
	}
	if err := codexCLI.Call(ctx, "thread/queue/start", object{"threadId": job.s.ID, "queuedSubmissionId": item.ID}, nil); err != nil {
		return waiting
	}
	return ""
}
