// Caston · 本地配置、运行状态与 JSON 文件的原子替换。

package bridge

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"codex-feishu-bridge/internal/codex"
)

type config struct {
	AppID  string `json:"app_id"`
	Secret string `json:"app_secret"`
	Owner  string `json:"open_id"`
	Chat   string `json:"chat_id,omitempty"`
	Codex  string `json:"codex,omitempty"`
}

type state struct {
	On        bool
	Thread    string
	Changed   int64
	Menu      []string
	Seen      map[string]int64
	Pending   []*report `json:",omitempty"`
	Recipient string    `json:",omitempty"`
}

var root string
var codexCLI codex.Client

func path(name string) string { return filepath.Join(root, name) }
func id() string {
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(data[:])
}

func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func readJSON(name string, dest any) error {
	data, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dest)
}

func saveJSON(name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(name), ".bridge-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), name)
}

func (b *bridge) persist() {
	if err := saveJSON(path("state.json"), b.state); err != nil {
		log.Printf("状态保存失败 %v", err)
	}
}
