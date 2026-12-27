// Caston · 串行发送飞书通知，按绑定状态取消旧消息并记录回执。

package bridge

import (
	"context"
	"encoding/json"
	"log"
	"time"
)

type outbound struct {
	epoch              int64
	content, kind, key string
}

func (b *bridge) sender(ctx context.Context) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			b.mu.Lock()
			b.retryReports(now)
			b.mu.Unlock()
		case msg := <-b.out:
			success := false
			for attempt := 0; attempt < 3; attempt++ {
				b.mu.Lock()
				valid := msg.epoch == b.state.Changed
				b.mu.Unlock()
				if !valid {
					break
				}
				err := b.api.Send(msg.kind, msg.content, msg.key)
				if err == nil {
					success = true
					break
				}
				log.Printf("飞书发送失败 %v", err)
				if attempt < 2 {
					select {
					case <-ctx.Done():
						return
					case <-time.After(time.Second << attempt):
					}
				}
			}
			b.mu.Lock()
			b.sent(msg, success)
			if !success && msg.epoch == b.state.Changed && (msg.kind == "file" || msg.kind == "image") {
				b.say("附件发送未确认，请检查飞书资源和消息权限。")
			}
			b.mu.Unlock()
		}
	}
}

func (b *bridge) push(kind string, data object) {
	raw, err := json.Marshal(data)
	if err != nil {
		log.Print(err)
		return
	}
	select {
	case b.out <- outbound{b.state.Changed, string(raw), kind, id()}:
	default:
		log.Print("飞书发送队列已满")
	}
}

func (b *bridge) say(msg string) { b.push("text", object{"text": msg}) }
