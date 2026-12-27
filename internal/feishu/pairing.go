// Caston · 通过个人机器人扫码注册接口获取配对信息。

package feishu

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/skip2/go-qrcode"
)

type Registration struct {
	Methods  []string `json:"supported_auth_methods"`
	Code     string   `json:"device_code"`
	URL      string   `json:"verification_uri_complete"`
	Expires  int      `json:"expire_in"`
	Interval int
	Error    string
	App      string `json:"client_id"`
	Secret   string `json:"client_secret"`
	User     struct {
		ID string `json:"open_id"`
	} `json:"user_info"`
}

func register(action string, params url.Values) (Registration, error) {
	var r Registration
	params.Set("action", action)
	res, err := (&http.Client{Timeout: 15 * time.Second}).PostForm("https://accounts.feishu.cn/oauth/v1/app/registration", params)
	if err != nil {
		return r, err
	}
	defer res.Body.Close()
	if err = json.NewDecoder(res.Body).Decode(&r); err != nil {
		return r, err
	}
	if r.Error != "" && r.Error != "authorization_pending" && r.Error != "slow_down" {
		return r, fmt.Errorf("注册未完成 %s", r.Error)
	}
	if res.StatusCode >= 400 && r.Error == "" {
		return r, fmt.Errorf("飞书注册 HTTP %d", res.StatusCode)
	}
	return r, nil
}

func Pair(image string) (Registration, error) {
	r, err := register("init", url.Values{})
	if err != nil {
		return Registration{}, err
	}
	supported := false
	for _, m := range r.Methods {
		if m == "client_secret" {
			supported = true
		}
	}
	if !supported {
		return Registration{}, errors.New("当前租户不支持个人机器人扫码注册")
	}
	qr, err := register("begin", url.Values{"archetype": {"PersonalAgent"}, "auth_method": {"client_secret"}, "request_user_info": {"open_id"}})
	if err != nil {
		return Registration{}, err
	}
	if qr.Code == "" || qr.URL == "" {
		return Registration{}, errors.New("飞书未返回配对信息")
	}

	if image == "" {
		code, err := qrcode.New(qr.URL, qrcode.Medium)
		if err != nil {
			return Registration{}, err
		}
		fmt.Print(code.ToSmallString(false))
	} else {
		if err = qrcode.WriteFile(qr.URL, qrcode.Medium, 480, image); err != nil {
			return Registration{}, err
		}
		defer os.Remove(image)
		viewer := "xdg-open"
		args := []string{image}
		if runtime.GOOS == "darwin" {
			viewer = "open"
		} else if runtime.GOOS == "windows" {
			viewer = "rundll32.exe"
			args = []string{"url.dll,FileProtocolHandler", image}
		}
		if err = exec.Command(viewer, args...).Start(); err != nil {
			fmt.Println("请在本机打开", image)
		}
	}
	fmt.Println("请用飞书扫码并确认创建机器人。")
	if qr.Expires <= 0 {
		qr.Expires = 600
	}
	interval := time.Duration(max(2, qr.Interval)) * time.Second
	for end := time.Now().Add(time.Duration(qr.Expires) * time.Second); time.Now().Before(end); {
		time.Sleep(interval)
		result, e := register("poll", url.Values{"device_code": {qr.Code}, "tp": {"ob_app"}})
		if e != nil {
			return Registration{}, e
		}
		if result.Error == "slow_down" {
			interval += 5 * time.Second
		}
		if result.App == "" || result.Secret == "" {
			continue
		}
		return result, nil
	}
	return Registration{}, errors.New("二维码已过期，请重试")
}
