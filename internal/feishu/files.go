// Caston · 上传已验证的文件，分段下载消息资源并核对范围。

package feishu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
)

var safeResource = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

func (a *Client) Download(ctx context.Context, r Resource, dest string, limit int64) (int64, error) {
	if !safeResource.MatchString(r.Message) || !safeResource.MatchString(r.Key) {
		return 0, errors.New("附件标识无效")
	}
	token, err := a.accessToken()
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://open.feishu.cn/open-apis/im/v1/messages/"+r.Message+"/resources/"+r.Key+"?type="+r.Kind, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return 0, err
	}
	// Caston：飞书图片带 Range 时可能返回缺少 Content-Range 的 206，图片直接限量读取完整响应。
	n, err := a.readResource(req, f, limit, r.Kind == "file")
	closed := f.Close()
	if err != nil {
		return 0, err
	}
	return n, closed
}

// Caston：飞书大文件需要分段读取。逐段校验范围，不能将截断内容作为完整附件提交。
func (a *Client) readResource(req *http.Request, dst io.Writer, limit int64, ranged bool) (int64, error) {
	var offset, total int64
	for {
		last := min(offset+(1<<20), limit) - 1
		if total > 0 {
			last = min(last, total-1)
		}
		if last < offset {
			return 0, errors.New("附件超过大小限制")
		}
		if ranged {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, last))
		}
		resp, err := a.httpClient().Do(req)
		if err != nil {
			return 0, err
		}
		switch {
		case resp.StatusCode == http.StatusOK && offset == 0:
			if resp.ContentLength > limit {
				resp.Body.Close()
				return 0, errors.New("附件超过大小限制")
			}
			n, err := io.Copy(dst, io.LimitReader(resp.Body, limit+1))
			resp.Body.Close()
			if err != nil {
				return 0, err
			}
			if n == 0 || n > limit {
				return 0, errors.New("附件为空或超出大小限制")
			}
			return n, nil
		case resp.StatusCode == http.StatusPartialContent && ranged:
			// Caston：只在首段没有范围信息且尚未写入时重试一次完整下载，不拼接未经核实的分段。
			if offset == 0 && resp.Header.Get("Content-Range") == "" {
				resp.Body.Close()
				req.Header.Del("Range")
				ranged = false
				continue
			}
			var start, end, size int64
			_, err = fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &end, &size)
			if err != nil || start != offset || end < start || end > last || end >= size || size > limit || total != 0 && size != total {
				resp.Body.Close()
				return 0, errors.New("附件大小或分段范围无效")
			}
			n, err := io.Copy(dst, io.LimitReader(resp.Body, end-start+2))
			resp.Body.Close()
			if err != nil || n != end-start+1 {
				return 0, errors.New("附件分段不完整")
			}
			total = size
			offset += n
			if offset == total {
				return total, nil
			}
		default:
			resp.Body.Close()
			if resp.StatusCode == 401 {
				a.invalidate(strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "))
			}
			return 0, fmt.Errorf("飞书资源 HTTP %d", resp.StatusCode)
		}
	}
}

func (a *Client) Upload(ctx context.Context, kind, contentType string, data io.Reader) (string, object, error) {
	token, err := a.accessToken()
	if err != nil {
		return "", nil, errors.New("无法获取飞书应用令牌")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://open.feishu.cn/open-apis/im/v1/"+kind+"s", data)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", contentType)
	resp, err := a.httpClient().Do(req)
	if err != nil {
		return "", nil, errors.New("飞书上传连接失败或超时")
	}
	defer resp.Body.Close()
	var res struct {
		Code int
		Data map[string]string
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&res); err != nil {
		return "", nil, errors.New("飞书上传响应无效")
	}
	key := kind + "_key"
	if resp.StatusCode != 200 || res.Code != 0 || res.Data[key] == "" {
		if resp.StatusCode == 401 {
			a.invalidate(token)
		}
		return "", nil, fmt.Errorf("飞书上传失败（HTTP %d，业务码 %d），请检查资源权限", resp.StatusCode, res.Code)
	}
	return kind, object{key: res.Data[key]}, nil
}
