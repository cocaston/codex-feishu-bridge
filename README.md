# Codex Feishu Bridge

简体中文 · [English](README.en.md) · [使用与排障](docs/usage.md) · [项目结构](docs/structure.md)

**在电脑上启动 Codex CLI，离开工位后用飞书接着聊。** 测试跑到一半需要授权，在手机上就能审批。想起漏测了空输入，给共享会话发「也测一下空输入」，Codex 会在当前工具调用结束后处理。

适合同时跑多个项目的个人开发者。相比单向通知工具，你可以在同一个私聊里切换项目，保留各自的对话上下文。一次只跟进一个会话，手机主要收到提问、审批和结果摘要。

桥接器在本机后台直连飞书，仅接受配对用户的私聊，无需公网回调地址或额外的 AI 服务。

## 安装

**仅在测试时最新的 Codex CLI 版本（0.180.0）上验证过，其他版本的兼容性尚未确认。** 请先安装并登录 Codex CLI。

| 下载 | 安装方式 |
| --- | --- |
| [Windows x64 · EXE](https://github.com/cocaston/codex-feishu-bridge/releases/latest/download/codex-feishu-bridge-windows-x64.exe) | 双击安装包，按向导安装。安装后重新打开终端。 |
| [Ubuntu x64 · DEB](https://github.com/cocaston/codex-feishu-bridge/releases/latest/download/codex-feishu-bridge-ubuntu-x64.deb) | 双击安装包，或在下载目录运行 `sudo apt install ./codex-feishu-bridge-ubuntu-x64.deb`。 |

未弹出向导或跳过扫码时，用普通用户运行 `codex-feishu-bridge setup`。SSH 会话默认在终端显示二维码，也可以用 `codex-feishu-bridge setup --terminal` 指定终端扫码。

1. 首次安装用飞书扫码确认创建机器人。已有配对会保留。用 `codex-feishu-bridge doctor` 检查配对状态，再在 Codex CLI 中输入 `/hooks`，核对并信任钩子。
2. 在电脑的目标会话发一条消息。Bridge 会在后台运行并随登录自启，请保持电脑在线、目标终端运行。
3. 飞书私聊机器人发送 `switch`，点击目标会话旁的「切换」。已标「当前」可跳过。发送 `/status`，看到「手机优先」就能直接补充任务。

## 会话兼容性

| 会话 | 通知、审批、`/queue` | 追加要求、答题、`/esc` |
| --- | --- | --- |
| 共享 CLI（手机优先） | 支持 | 支持 |
| 独立 CLI（`--no-daemon`） | 支持 | 不支持 |
| Codex 桌面应用内置会话 | 无法绑定 | 不支持 |

如果只看到「独立 CLI」，在电脑的工作项目目录运行 `codex --remote unix://` 新开共享会话，再用 `switch` 选中它。若共享服务尚未启动，先运行 `codex app-server daemon start`。

## 飞书操作

在电脑任一受监控的主会话发消息，桥接器会改绑到该会话并暂停手机通知。回到手机后，**第一条普通消息只唤醒，第二条才交给 Codex**。直接发 `switch` 或斜杠命令可立即执行。

| 飞书私聊 | 作用 |
| --- | --- |
| `switch`、`/switch`、`/list` | 翻页点选在线会话。用 `/switch 关键词` 按项目名或标题筛选 |
| `/current`、`/status` | 前者看绑定，后者看任务和队列。仅共享会话与登录的 ChatGPT 账号匹配时显示额度 |
| `/queue 也测一下空输入` | 留到下一轮处理。普通消息在共享会话空闲时直接开启新一轮 |
| `/esc` | 立即中断当前轮，无需确认。单发 `esc` 只是普通文字 |
| `/stop` | 只暂停手机通知，电脑上的任务继续 |
| `/sendfile output/report.pdf`、`/cancel` | 前者取回项目文件，后者取消正在收集或下载的附件 |
| `/`、`/help` | 查看命令 |

- **一组问题答完后统一提交。** 可点选或直接回复。多组并存时按提示发 `/answer 题号 回答`。审批可选「允许本次」「拒绝」或「永久允许」，永久授权需二次确认，仅适用于同一项目中参数完全相同的操作。
- **用飞书「语音转文字」口述任务。** 唤醒后可连续发图或文件，在最后一个附件后 3 秒内补充说明。想拿到成品，直接告诉 Codex「把报告发到手机」即可。

## TODO

- [ ] 在 macOS 上测试安装、登录自启和会话切换。
- [ ] 支持在独立 CLI（`--no-daemon`）中通过手机追加消息、答题和中断任务。
- [ ] 支持通过飞书绑定和操作 Codex 桌面客户端的 Agent 会话。

## 借鉴与致谢

手机交互沿用 [Codex CLI](https://github.com/openai/codex) 的追加输入和 Esc 中断方式。感谢 [飞书 Go SDK](https://github.com/larksuite/oapi-sdk-go) 提供长连接和卡片事件支持，感谢 [go-qrcode](https://github.com/skip2/go-qrcode) 提供配对二维码生成功能。
