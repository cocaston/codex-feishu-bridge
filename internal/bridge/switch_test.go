// Caston · 从飞书实际收到的卡片结构取按钮，验证多页选择、重复点击和目标下线。

package bridge

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type pickerButton struct {
	Text  struct{ Content string }
	Value struct{ Code string }
}

type pickerCard struct {
	Elements []struct {
		Text    struct{ Content string }
		Extra   pickerButton
		Actions []pickerButton
	}
}

func readPicker(t *testing.T, data []byte) pickerCard {
	t.Helper()
	var page pickerCard
	if err := json.Unmarshal(data, &page); err != nil || len(page.Elements) == 0 {
		t.Fatalf("invalid picker %v", err)
	}
	return page
}

func (c pickerCard) code(label string) string {
	for _, row := range c.Elements {
		for _, bt := range row.Actions {
			if bt.Text.Content == label {
				return bt.Value.Code
			}
		}
	}
	return ""
}

func nextPicker(t *testing.T, b *bridge, code string) pickerCard {
	t.Helper()
	result, update := b.choose(code)
	if code == "" || result == "" || update == nil {
		t.Fatalf("no card update %s", code)
	}
	data, err := json.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	return readPicker(t, data)
}

func pickerID(n int) string { return fmt.Sprintf("aaaaaaaa-bbbb-cccc-dddd-%012x", n) }

func TestSwitchManySessions(t *testing.T) {
	b := recoveryBridge(t)
	b.state.Thread = ""
	b.state.On = false
	for i := 1; i <= 200; i++ {
		sid := pickerID(i)
		b.live[sid] = session{ID: sid, Cwd: "/work/Mapping", Name: "同名会话", Updated: int64(201 - i)}
	}
	b.receive("first", "text", `{"text":"switch"}`)
	if !b.state.On || len(b.out) != 1 || len(b.inputs) != 0 {
		t.Fatal("first switch didn't open menu")
	}
	m := <-b.out
	if m.kind != "interactive" || strings.Contains(m.content, pickerID(1)) {
		t.Fatal("wrong card or leaked target")
	}
	page := readPicker(t, []byte(m.content))
	count := 0
	for {
		if len(page.Elements) > sessionsPerPage+1 {
			t.Fatal("too many rows")
		}
		for _, row := range page.Elements {
			if len(row.Actions) > 0 {
				continue
			}
			count++
			if !strings.Contains(row.Text.Content, shortID(pickerID(count))) || row.Extra.Text.Content != "切换" || row.Extra.Value.Code == "" {
				t.Fatalf("invalid option %d", count)
			}
		}
		next := page.code("下一页")
		if next == "" {
			break
		}
		page = nextPicker(t, b, next)
		if len(b.actions) != 1 || page.code("上一页") == "" {
			t.Fatal("stale page or missing back button")
		}
		if result, _ := b.choose(next); result != "" {
			t.Fatal("replayed page")
		}
	}
	if count != 200 {
		t.Fatal("truncated sessions", count)
	}
	page = nextPicker(t, b, page.code("上一页"))
	page = nextPicker(t, b, page.code("下一页"))
	code := page.Elements[1].Extra.Value.Code
	page = nextPicker(t, b, code)
	if b.state.Thread != pickerID(200) || page.Elements[1].Extra.Value.Code != "" || !strings.Contains(page.Elements[1].Text.Content, "当前") {
		t.Fatal("wrong selection")
	}
	if result, _ := b.choose(code); result != "" {
		t.Fatal("replayed selection")
	}
	nextPicker(t, b, page.Elements[0].Extra.Value.Code)
	if b.state.Thread != pickerID(199) || len(b.inputs) > 0 || len(b.out) > 0 {
		t.Fatal("cannot reuse picker")
	}
}

func TestSwitchFiltersAndOffline(t *testing.T) {
	b := recoveryBridge(t)
	b.live[originalID] = session{ID: originalID, Cwd: "/work/first"}
	id := pickerID(2)
	b.live[id] = session{ID: id, Cwd: "/work/Mapping", Name: "很长的标题用来验证按末尾未显示的字符筛选地图"}
	for _, q := range []string{"mapping", "地图"} {
		b.route("/switch " + q)
		page := readPicker(t, []byte((<-b.out).content))
		if len(page.Elements) != 2 || page.code("全部会话") == "" || b.state.Thread != originalID {
			t.Fatal("filter", q)
		}
		page = nextPicker(t, b, page.code("全部会话"))
		if len(page.Elements) != 3 {
			t.Fatal("all")
		}
	}
	b.route("/switch")
	page := readPicker(t, []byte((<-b.out).content))
	code := page.Elements[0].Extra.Value.Code
	delete(b.live, id)
	b.live[pickerID(1)] = session{ID: pickerID(1), Updated: 50}
	msg, update := b.choose(code)
	if !strings.Contains(msg, "离线") || update == nil || b.state.Thread != originalID {
		t.Fatal("offline selection redirected")
	}
	b.route("/switch unknown")
	empty := readPicker(t, []byte((<-b.out).content))
	if empty.code("全部会话") == "" {
		t.Fatal("empty results trapped user")
	}
	b.route("switch to another task")
	if len(b.inputs) != 1 {
		t.Fatal("ordinary text intercepted")
	}
}
