// Caston · 验证私聊身份，仅将已配对用户的消息和卡片操作交给桥接器。

package feishu

import (
	"context"
	"log"

	core "github.com/larksuite/oapi-sdk-go/v3/core"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	im "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	"github.com/larksuite/oapi-sdk-go/v3/ws"
)

func ptr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (a *Client) Connect(ctx context.Context, receive func(mid, kind, raw string), choose func(string) (string, object)) error {
	handler := dispatcher.NewEventDispatcher("", "")
	handler.OnP2MessageReceiveV1(func(ctx context.Context, e *im.P2MessageReceiveV1) error {
		if e.Event == nil || e.Event.Message == nil || e.Event.Sender == nil {
			return nil
		}
		msg, user := e.Event.Message, e.Event.Sender
		if user.SenderId == nil || ptr(user.SenderId.OpenId) != a.Owner || ptr(user.SenderType) != "user" || ptr(msg.ChatType) != "p2p" || ptr(msg.MessageId) == "" {
			return nil
		}
		if a.Chat != "" && a.Chat != ptr(msg.ChatId) {
			return nil
		}
		receive(ptr(msg.MessageId), ptr(msg.MessageType), ptr(msg.Content))
		return nil
	})
	handler.OnP2CardActionTrigger(func(ctx context.Context, e *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error) {
		v := e.Event
		response := &callback.CardActionTriggerResponse{Toast: &callback.Toast{Type: "warning", Content: "请求已失效或不属于当前会话"}}
		if v == nil || v.Operator == nil || v.Operator.OpenID != a.Owner || v.Action == nil || v.Context == nil {
			return response, nil
		}
		if a.Chat != "" && v.Context.OpenChatID != a.Chat {
			return response, nil
		}
		code, _ := v.Action.Value["code"].(string)
		// Caston：按钮只携带随机索引。动作和参数都来自本机生成的原始请求。
		handled, update := choose(code)
		if handled != "" {
			response.Toast = &callback.Toast{Type: "success", Content: handled}
			if update != nil {
				response.Card = &callback.Card{Type: "raw", Data: update}
			}
		}
		return response, nil
	})
	client := ws.NewClient(a.AppID, a.Secret, ws.WithEventHandler(handler), ws.WithAutoReconnect(true),
		ws.WithLogLevel(core.LogLevelError), ws.WithOnReady(func() { log.Println("飞书长连接已建立") }),
		ws.WithOnReconnecting(func() { log.Println("飞书重连中") }), ws.WithOnReconnected(func() { log.Println("飞书已重连") }))
	return client.Start(ctx)
}
