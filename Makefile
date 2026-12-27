# Caston · Desktop releases target Ubuntu and Windows x64.
NAME := codex-feishu-bridge
TARGETS := linux-amd64 linux-arm64 darwin-amd64 darwin-arm64 windows-amd64 windows-arm64
.PHONY: build check release $(TARGETS)

build:
	CGO_ENABLED=0 go build -trimpath -tags nethttpomithttp2 -ldflags="-s -w" -o bin/$(NAME) .

check:
	@test -z "$$(gofmt -l main.go internal)" || { gofmt -l main.go internal; exit 1; }
	go vet ./...
	go test -race ./...

release: linux-amd64 windows-amd64
	sh packaging/build.sh

$(TARGETS):
	CGO_ENABLED=0 GOOS=$(word 1,$(subst -, ,$@)) GOARCH=$(word 2,$(subst -, ,$@)) go build -p 4 -trimpath -tags nethttpomithttp2 -ldflags="-s -w" -o dist/$@/$(NAME)$(if $(findstring windows,$@),.exe,) .
