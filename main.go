// Caston · Codex Feishu Bridge 命令行入口。
package main

import (
	"log"
	"os"

	"codex-feishu-bridge/internal/bridge"
)

func main() {
	if err := bridge.Run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
