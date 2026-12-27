// Caston · 只查询与当前会话匹配的 ChatGPT 账号额度。

package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func (c Client) Quota(ctx context.Context, s Session) string {
	// Caston：只在服务核实当前登录账号与会话一致后显示额度。
	if s.Provider != "openai" || (s.User == "" && s.Account == "") {
		return ""
	}
	var user struct {
		Account          struct{ Type string }
		UserID           string
		WorkspaceRouting struct{ ChatGPTAccountID string }
	}
	if c.Call(ctx, "account/read", object{"refreshToken": false}, &user) != nil || user.Account.Type != "chatgpt" ||
		s.User != "" && s.User != user.UserID || s.Account != "" && s.Account != user.WorkspaceRouting.ChatGPTAccountID {
		return ""
	}
	var raw json.RawMessage
	if c.Call(ctx, "account/rateLimits/read", object{}, &raw) != nil {
		return ""
	}
	return formatQuota(raw)
}

func formatQuota(data []byte) string {
	type window struct {
		UsedPercent        *float64
		WindowDurationMins int
		ResetsAt           int64
	}
	var limits struct {
		RateLimits struct {
			Primary, Secondary *window
			Credits            *struct {
				HasCredits bool
				Balance    string
			}
		}
	}
	if json.Unmarshal(data, &limits) != nil {
		return ""
	}
	var parts []string
	for _, w := range []*window{limits.RateLimits.Primary, limits.RateLimits.Secondary} {
		if w == nil || w.UsedPercent == nil {
			continue
		}
		label := map[int]string{300: "5小时", 10080: "7天"}[w.WindowDurationMins]
		if label == "" {
			label = fmt.Sprintf("%d分钟", w.WindowDurationMins)
		}
		line := fmt.Sprintf("%s剩 %.0f%%", label, max(0, 100-*w.UsedPercent))
		if w.ResetsAt > 0 {
			line += " · " + time.Unix(w.ResetsAt, 0).Format("01/02 15:04") + " 重置"
		}
		parts = append(parts, line)
	}
	if c := limits.RateLimits.Credits; c != nil && c.HasCredits && c.Balance != "" {
		parts = append(parts, "积分 "+c.Balance)
	}
	return strings.Join(parts, "\n")
}
