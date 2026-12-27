# Codex Feishu Bridge

[简体中文](README.md) · English · [Usage and troubleshooting](docs/usage.en.md) · [Project structure (中文)](docs/structure.md)

**Start a Codex CLI task at your desk and continue it in Feishu.** If a test run needs permission, review the request on your phone. Send “Check empty input too” to a shared session and Codex will pick it up when the current tool call finishes.

Built for individual developers who step away during long tasks or work across several projects. Beyond one-way alerts, you can switch projects in one DM and keep each conversation’s context. Follow one session at a time and get questions, approvals, and short results.

A local background service connects directly to Feishu and accepts DMs only from the paired user. No public callback URL or extra AI service is needed.

## Install

**Tested only with Codex CLI 0.180.0, the latest version at the time of testing. Compatibility with other versions is unverified.** Install Codex CLI and sign in first.

| Download | Installation |
| --- | --- |
| [Windows x64 · EXE](https://github.com/cocaston/codex-feishu-bridge/releases/latest/download/codex-feishu-bridge-windows-x64.exe) | Double-click the installer, follow the wizard, then reopen your terminal. |
| [Ubuntu x64 · DEB](https://github.com/cocaston/codex-feishu-bridge/releases/latest/download/codex-feishu-bridge-ubuntu-x64.deb) | Double-click the package or run `sudo apt install ./codex-feishu-bridge-ubuntu-x64.deb` from the download directory. |

If the wizard doesn't open or you skipped pairing, run `codex-feishu-bridge setup` as your regular user. Over SSH, the QR code appears in the terminal automatically. You can also run `codex-feishu-bridge setup --terminal` to request it explicitly.

1. On first install, scan the QR code in Feishu and confirm bot creation. Existing pairings are preserved. Run `codex-feishu-bridge doctor` to check pairing, then use `/hooks` in Codex CLI to review and trust the installed hooks.
2. Send a message in the target session. The bridge runs in the background and starts at sign-in. Keep the computer online and the terminal running.
3. DM the bot `switch`. Tap **切换** (Switch) next to the session unless it’s marked **当前** (Current). Send `/status`. **手机优先** (Phone priority) means you can send follow-ups directly.

## Which sessions work?

| Session | Notifications, approvals, `/queue` | Follow-ups, answers, `/esc` |
| --- | --- | --- |
| Shared CLI (手机优先) | Yes | Yes |
| Standalone CLI (`--no-daemon`) | Yes | No |
| Sessions inside Codex Desktop | Cannot bind | No |

If you only see **独立 CLI** (Standalone CLI), run `codex --remote unix://` in your work project to open a shared session, then select it with `switch`. If the daemon isn’t running, start it first with `codex app-server daemon start`.

## Using your phone

**Back at your desk?** Sending a message in any monitored main session binds the bridge to that session and pauses phone notifications. **Away again?** The first ordinary DM only wakes notifications. The second goes to Codex. Send `switch` or a slash command to run it immediately.

| Feishu DM | Action |
| --- | --- |
| `switch`, `/switch`, `/list` | Browse online sessions and tap to switch. Filter by project or title with `/switch keyword` |
| `/current`, `/status` | Check the binding or see task and queue details. Quota appears only for a shared session matching the signed-in ChatGPT account |
| `/queue Check empty input too` | Save a message for the next turn. An ordinary DM starts a turn immediately when the shared session is idle |
| `/esc` | Interrupt the current turn immediately without confirmation. Plain `esc` is text |
| `/stop` | Pause notifications and leave the task running |
| `/sendfile output/report.pdf`, `/cancel` | Retrieve a project file or cancel incoming attachments during collection or download |
| `/`, `/help` | Show commands |

- **Questions and approvals.** Codex receives each set of answers together after the last question. For overlapping sets, use `/answer ID reply` as prompted. Allow once, deny, or confirm twice to permanently allow the exact same operation and arguments in this project.
- **Voice and attachments.** Use Feishu speech-to-text to dictate. Once notifications are on, send images or files and add a caption within three seconds of the last attachment. To receive a result, ask Codex to “send the report to my phone.”

## TODO

- [ ] Test installation, startup at sign-in, and session switching on macOS.
- [ ] Support follow-up messages, answers, and task interruption from phones in standalone CLI sessions (`--no-daemon`).
- [ ] Support binding to and interacting with Codex Desktop agent sessions through Feishu.

## Inspiration and thanks

Phone input follows [Codex CLI](https://github.com/openai/codex) conventions for steering and Esc. Thanks to the [Feishu Go SDK](https://github.com/larksuite/oapi-sdk-go) for persistent connections and card events, and to [go-qrcode](https://github.com/skip2/go-qrcode) for pairing QR codes.
