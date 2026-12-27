// Caston · Codex 本地控制连接、握手与 RPC 收发。

// Package codex 读取本机 CLI 会话，并通过共享服务的 RPC 接口与在线会话交互。
package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/gorilla/websocket"
)

type Client struct{ Home string }

type object = map[string]any

var unavailable = errors.New("当前终端未接入可用的 Codex 后台服务")
var ErrUncertain = errors.New("投递结果未确认，请先查看终端再决定是否重发")

func localRemote(addr string) bool {
	if strings.HasPrefix(addr, "unix://") {
		return true
	}
	u, e := url.Parse(addr)
	return e == nil && u.Scheme == "ws" && net.ParseIP(u.Hostname()).IsLoopback() && u.User == nil
}

// Caston：默认只连接 CLI 已有的本机控制套接字，不启动服务，不连接公网。
func (c Client) dial(ctx context.Context) (*websocket.Conn, error) {
	addr := os.Getenv("CODEX_FEISHU_REMOTE")
	if addr == "" {
		addr = "unix://"
	}
	if !localRemote(addr) {
		return nil, unavailable
	}
	dialer := websocket.Dialer{}
	if strings.HasPrefix(addr, "unix://") {
		socket := strings.TrimPrefix(addr, "unix://")
		if socket == "" {
			socket = filepath.Join(c.Home, "app-server-control", "app-server-control.sock")
		}
		dialer.NetDialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}
		addr = "ws://localhost/"
	}
	ws, _, err := dialer.DialContext(ctx, addr, nil)
	if err != nil {
		return nil, unavailable
	}
	ws.SetReadLimit(8 << 20)
	return ws, nil
}

type Packet struct {
	ID             json.RawMessage
	Method         string
	Params, Result json.RawMessage
	Error          *struct{ Code int }
}

// Caston：只在握手和订阅阶段同步等回复。服务端请求也有 id，不能误当成 RPC 回执。
func Exchange(ws *websocket.Conn, seq int, method string, params object, out any, event func(Packet)) error {
	if ws.WriteJSON(object{"id": seq, "method": method, "params": params}) != nil {
		return ErrUncertain
	}
	for {
		var msg Packet
		if ws.ReadJSON(&msg) != nil {
			return ErrUncertain
		}
		if msg.Method != "" {
			if event != nil {
				event(msg)
			}
			continue
		}
		if string(msg.ID) != fmt.Sprint(seq) {
			continue
		}
		if msg.Error != nil {
			return fmt.Errorf("Codex 拒绝 %s (%d)", method, msg.Error.Code)
		}
		if out != nil {
			return json.Unmarshal(msg.Result, out)
		}
		return nil
	}
}

func (c Client) Connect(ctx context.Context) (*websocket.Conn, error) {
	ws, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		ws.SetWriteDeadline(deadline)
		ws.SetReadDeadline(deadline)
	}
	init := object{"clientInfo": object{"name": "codex_feishu_bridge", "version": "0.1.0"}, "capabilities": object{"experimentalApi": true}}
	if Exchange(ws, 0, "initialize", init, nil, nil) != nil || ws.WriteJSON(object{"method": "initialized"}) != nil {
		ws.Close()
		return nil, unavailable
	}
	return ws, nil
}

func (c Client) Call(ctx context.Context, method string, params object, out any) error {
	ws, err := c.Connect(ctx)
	if err != nil {
		return err
	}
	defer ws.Close()
	return Exchange(ws, 1, method, params, out, nil)
}
