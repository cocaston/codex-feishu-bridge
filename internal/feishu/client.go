// Caston · 飞书访问令牌、接口请求和消息发送。

// Package feishu 负责飞书扫码注册、鉴权、私聊事件和消息资源传输。
package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type object = map[string]any

type Client struct {
	mu                         sync.Mutex
	HTTP                       *http.Client
	AppID, Secret, Owner, Chat string
	token                      string
	expires                    time.Time
}

func (a *Client) post(endpoint string, body object, token string) (string, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequest("POST", "https://open.feishu.cn/open-apis/"+endpoint, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	res, err := a.httpClient().Do(req.WithContext(ctx))
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var reply struct {
		Code   int
		Token  string `json:"tenant_access_token"`
		Expire int
	}
	if err = json.NewDecoder(res.Body).Decode(&reply); err != nil {
		return "", err
	}
	if res.StatusCode != 200 || reply.Code != 0 {
		if token != "" {
			a.invalidate(token)
		}
		return "", fmt.Errorf("飞书返回 HTTP %d，业务码 %d", res.StatusCode, reply.Code)
	}
	if token == "" {
		a.expires = time.Now().Add(time.Duration(reply.Expire-60) * time.Second)
	}
	return reply.Token, nil
}

func (a *Client) httpClient() *http.Client {
	if a.HTTP != nil {
		return a.HTTP
	}
	return http.DefaultClient
}

func (a *Client) invalidate(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token == token {
		a.token = ""
	}
}

func (a *Client) accessToken() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token == "" || time.Now().After(a.expires) {
		token, err := a.post("auth/v3/tenant_access_token/internal", object{"app_id": a.AppID, "app_secret": a.Secret}, "")
		if err != nil {
			return "", err
		}
		if token == "" {
			return "", errors.New("无法取得应用令牌")
		}
		a.token = token
	}
	return a.token, nil
}

func (a *Client) Send(kind, content, key string) error {
	token, err := a.accessToken()
	if err != nil {
		return err
	}
	typ, receiver := "open_id", a.Owner
	if a.Chat != "" {
		typ, receiver = "chat_id", a.Chat
	}
	_, err = a.post("im/v1/messages?receive_id_type="+url.QueryEscape(typ), object{"msg_type": kind, "receive_id": receiver, "content": content, "uuid": key}, token)
	return err
}
