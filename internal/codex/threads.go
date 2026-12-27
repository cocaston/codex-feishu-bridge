// Caston · 读取共享服务已加载的会话，避免唤醒离线会话。

package codex

import "context"

type ThreadInfo struct {
	Thread struct {
		ID     string
		Status struct{ Type string }
	}
}

func (info ThreadInfo) Online(tid string) bool {
	return info.Thread.ID == tid && (info.Thread.Status.Type == "active" || info.Thread.Status.Type == "idle")
}

// Caston：菜单只查询后台已加载的会话，不通过尝试恢复来探测其他终端。
func (c Client) LoadedThreads(ctx context.Context) (map[string]bool, error) {
	var result struct{ Data []string }
	if err := c.Call(ctx, "thread/loaded/list", object{}, &result); err != nil {
		return nil, err
	}
	loaded := make(map[string]bool, len(result.Data))
	for _, tid := range result.Data {
		loaded[tid] = true
	}
	return loaded, nil
}
