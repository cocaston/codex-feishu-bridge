# Usage and troubleshooting

[Back to README](../README.en.md) · [简体中文](usage.md)

## Sent a DM but nothing happened?

1. Send `/status`. If the previous reply only said “已开启手机通知” (notifications enabled), that message woke the bridge. Send your task again.
2. Check the project and session. Sending a message in any monitored main session on the computer changes the binding and pauses notifications. Filter with `/switch keyword` or send `switch` to browse six sessions per page. Old messages stay with their original session.
3. For **独立 CLI** (Standalone CLI), send `/queue task` to queue work explicitly. Switch to a shared CLI to steer the current turn, answer questions, or interrupt. If no sessions are online, open Codex CLI on your computer.
4. If delivery is uncertain, check the original terminal before resending. The bridge won’t retry that input automatically.

## Check the connection on your computer

Ubuntu and Windows installers provide the same command. On Windows, close and reopen the terminal to load your user PATH. If you built from source on macOS, use `~/.local/bin/codex-feishu-bridge`.

```sh
codex-feishu-bridge version
codex-feishu-bridge doctor
```

`doctor` lists the pairing status, online main sessions, and sessions supporting phone priority. For a custom local endpoint, set `CODEX_FEISHU_REMOTE` on the bridge service. Replace `doctor` in the command above with one of these subcommands.

| Subcommand | Action |
| --- | --- |
| `setup --terminal` | Show a QR code in an interactive terminal without X11. SSH sessions select terminal mode automatically |
| `setup` | Pair and start the service on first use. Keep an existing configuration by default or scan a new QR code to replace it, then run `restart` to reconnect |
| `restart` | Restart the service. It reconnects automatically after a brief interruption and checks for missed summaries for the current binding. Replays skip attachments |
| `grants` | List permanent approval IDs, projects, tools, and argument summaries |
| `revoke ID` | Replace `ID` with the approval ID from `grants` to revoke it |

Linux uses a systemd user service, macOS a LaunchAgent, and Windows a scheduled task at sign-in. On Windows, locking the screen keeps the bridge running. Signing out stops it. The bridge reads JSONL records in `~/.codex/sessions/` without a separate SQLite installation or a second copy of your full conversations.

## Questions and permissions

Tap a choice, reply with its number, or type an answer. Pausing notifications, switching sessions, question expiry, or a restart clears unsubmitted answers. Handle permissions separately on the approval card. A permanent approval applies only when the bot, user, working directory, tool, and full arguments match. Handle sensitive or expired requests on your computer.

## Voice, images, and files

Voice-plus-text works when Feishu includes the transcript. If only a recording arrives, the bot suggests using speech-to-text. The bridge does not download voice recordings.

Attachments require the Feishu app permission `im:resource`. Each batch accepts up to eight items. Add a caption within three seconds of the last attachment to send it with the batch. Without a caption, Codex receives a request to summarize the attachments. The bridge periodically removes temporary attachments older than 24 hours.

| Direction | Per attachment | Per batch |
| --- | --- | --- |
| Phone → computer | Images under 100 MB, files up to 30 MiB | Under 100 MB |
| Computer → phone | Image messages up to 10 MiB, larger project images sent as files, files up to 30 MiB | Up to 30 MiB |

With notifications on, Codex can deliver originals by putting `[附件](project-relative path)` on its own line in the final answer. The bridge also sends common output files created or updated during the turn and linked in the answer. Only new images explicitly shown during the current turn, such as login QR codes, can come from the system temp directory. These images are limited to 10 MiB.

## Installation and removal

- On Windows the installer runs for your account. Remove it under Settings → Apps → Installed apps. The installer is unsigned, so Windows may show an unknown publisher warning.
- On Ubuntu the pairing wizard opens automatically for a single active local desktop session. If it doesn’t appear, you postponed it, or you switched accounts, open **Codex Feishu Bridge** from the applications menu. Confirm setup for your account, then scan the code. On shared computers, each configured user can right-click the application icon and choose **Remove bridge for current user** before removing the system package. Pairing information is retained.
- To build both installers on Ubuntu, install Go 1.23.2 or later, Make, dpkg, NSIS, and Python 3 Pillow. Run `make release` at the repository root. The installers in `dist/release/` work without these build tools.
