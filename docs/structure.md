# Codex Feishu Bridge 项目结构

程序只有一个入口。运行 `go build .` 即可在根目录构建，所有业务代码都在 `internal/` 内。相互依赖的会话状态和操作放在 `bridge` 内，按功能分文件。

## 修改功能时从哪里看

| 要修改的行为 | 入口与协作文件 |
| --- | --- |
| 飞书唤醒、暂停、换绑 | `feishu/events.go` 接收私聊，`bridge/commands.go` 识别命令，`bridge/binding.go` 更新绑定并作废旧请求 |
| 手机追加、排队或中断 | `bridge/delivery.go` 投递消息，`bridge/queue.go` 只处理显式排队的消息，`codex/client.go` 负责本机 RPC |
| 提问与审批 | `bridge/subscription.go` 接收原生问题，`bridge/questions.go` 收齐答案。权限请求经 `bridge/hooks.go` 交给 `bridge/permissions.go` 单独校验 |
| 在线会话列表 | `codex/sessions.go` 读取写锁与会话记录，`bridge/watch.go` 跟踪变化，`bridge/switch.go` 生成分页卡片 |
| 图片与文件 | `bridge/attachments.go` 合并手机输入，`bridge/sendfile.go` 核对交付文件，`feishu/files.go` 负责网络传输 |
| 通知与重连 | `bridge/reports.go` 去重及补发，`bridge/outbox.go` 在发送前核对绑定，`feishu/events.go` 维护长连接 |

## 目录和文件

下列清单包含受 Git 管理的源码、文档和资源。测试文件紧邻被测代码。构建生成的 `bin/` 和 `dist/` 不参与提交。

```text
codex-feishu-bridge/
├── assets/  图标与标志
│   ├── icon.png  位图图标
│   ├── icon.svg  矢量图标
│   ├── logo.png  位图标志
│   └── logo.svg  矢量标志
├── docs/  项目与使用文档
│   ├── structure.md  项目结构与开发检查
│   ├── usage.en.md  英文使用与排障
│   └── usage.md  中文使用与排障
├── internal/  只在本项目内使用的 Go 包
│   ├── bridge/  会话状态、消息路由与跨端交互
│   │   ├── attachments.go  按收到的顺序合并手机附件，在会话切换和超时时取消投递
│   │   ├── attachments_test.go  使用本地替身验证附件接口和会话隔离，不连接真实飞书
│   │   ├── binding.go  管理绑定、暂停和过期状态，切换时作废旧请求
│   │   ├── bridge.go  桥接器持有会话状态，协调订阅、投递、审批和文件传输
│   │   ├── cards.go  生成交互卡片，并核对一次性按钮与对应请求
│   │   ├── cli.go  解析子命令、定位配置并启动相应的操作
│   │   ├── commands.go  解析手机指令并路由到当前绑定的会话
│   │   ├── delivery.go  手机输入的投递、原生追加和当前轮次中断
│   │   ├── hook_install.go  安装与移除当前用户的 Codex 钩子，保留其他配置
│   │   ├── hook_install_test.go  验证各平台钩子命令和重复安装，不触发实际钩子
│   │   ├── hooks.go  接收 Codex 的本机回环请求并分发钩子事件
│   │   ├── offline.go  只跟踪电脑上的在线会话，离线后由用户选择切换目标
│   │   ├── offline_test.go  在隔离目录中验证离线检测、卡片和在线切换
│   │   ├── outbox.go  串行发送飞书通知，按绑定状态取消旧消息并记录回执
│   │   ├── permissions.go  PermissionRequest 审批与精确授权的存取和撤销
│   │   ├── priority_test.go  验证首条命令、当前轮次中断和异步答题
│   │   ├── questions.go  按组收集答案，使用原问题标识回复
│   │   ├── questions_test.go  通过本机 WebSocket 核对原生答题、请求编号和旧卡片隔离
│   │   ├── queue.go  检查显式排队消息是否需要启动，避免重试时重复执行
│   │   ├── queue_test.go  验证中断后入队未执行、并发发送和旧绑定保护
│   │   ├── reports.go  结果摘要、投递去重与重启补发
│   │   ├── reports_test.go  验证重启补偿、收件人隔离及发送确认
│   │   ├── sendfile.go  核对项目文件与临时二维码，按当前绑定发送原件
│   │   ├── sendfile_test.go  自动交付只针对绑定会话的实时结果，重放和普通引用不发送
│   │   ├── setup.go  展示现有配置，只有成功配对并复核原文件后才更新凭据
│   │   ├── setup_test.go  使用临时目录和模拟扫码结果验证配对流程
│   │   ├── status.go  汇总会话、队列和额度用于状态卡片
│   │   ├── storage.go  本地配置、运行状态与 JSON 文件的原子替换
│   │   ├── subscription.go  维护绑定会话的原生订阅及事件分发
│   │   ├── switch.go  飞书会话选择卡。每一行直接关联在线会话，手机端无需复制编号
│   │   ├── switch_test.go  从飞书实际收到的卡片结构取按钮，验证多页选择、重复点击和目标下线
│   │   └── watch.go  按时间顺序处理终端新增事件，并维护在线会话列表
│   ├── codex/  本机 CLI 通信与会话发现
│   │   ├── client.go  Codex 本地控制连接、握手与 RPC 收发
│   │   ├── quota.go  只查询与当前会话匹配的 ChatGPT 账号额度
│   │   ├── quota_test.go  使用回环测试服务，核对拆包后账号归属判断和额度查询顺序
│   │   ├── rollouts.go  从 Codex 的 JSONL 记录发现主会话，只用名称索引补充显示标题
│   │   ├── rollouts_test.go  验证主会话隔离、名称更新及不完整的 JSONL 记录
│   │   ├── sessions.go  从写锁和 JSONL 记录还原在线会话状态
│   │   └── threads.go  读取共享服务已加载的会话，避免唤醒离线会话
│   ├── feishu/  飞书鉴权、长连接和资源传输
│   │   ├── client.go  飞书访问令牌、接口请求和消息发送
│   │   ├── events.go  验证私聊身份，仅将已配对用户的消息和卡片操作交给桥接器
│   │   ├── files.go  上传已验证的文件，分段下载消息资源并核对范围
│   │   ├── files_test.go  核对分段下载、响应范围与截断内容处理
│   │   ├── messages.go  解析文字、语音转写、图文和文件资源
│   │   └── pairing.go  通过个人机器人扫码注册接口获取配对信息
│   └── service/  系统服务与子进程管理
│       ├── background_other.go  Unix 上的后台子进程沿用服务管理器的运行环境
│       ├── background_windows.go  飞书投递及状态查询使用无控制台子进程，避免弹出 Windows Terminal
│       ├── background_windows_test.go  验证辅助命令从启动起就没有控制台，且保留退出状态
│       ├── service.go  管理已注册的用户服务及启动器生命周期
│       └── start.go  首次配对后注册并启动后台服务
├── packaging/  生成桌面安装包
│   ├── ubuntu/  Ubuntu 软件包和桌面集成
│   │   ├── configure  当前桌面用户的安装与配对提示
│   │   ├── control  Debian 软件包元数据与依赖
│   │   ├── desktop  应用菜单入口与移除服务操作
│   │   ├── postinst  选择唯一的本地桌面会话启动配置
│   │   └── prerm  卸载前清理相应的用户服务
│   ├── windows/  Windows 安装向导和后台启动器
│   │   ├── Launcher.cs  无窗口启动后台程序
│   │   └── installer.nsi  NSIS 安装与卸载向导
│   └── build.sh  封装 x64 安装包
├── scripts/  用户级安装和卸载脚本
│   ├── install.ps1  Windows 安装与卸载
│   ├── install.sh  Linux 和 macOS 安装
│   └── uninstall.sh  Linux 和 macOS 卸载
├── .gitignore  本地配置、日志与构建产物的忽略规则
├── LICENSE  MIT 许可证
├── Makefile  构建、检查和打包入口
├── README.en.md  英文入门说明
├── README.md  中文入门说明
├── go.mod  Go 模块名、工具链要求和依赖
├── go.sum  依赖校验和
└── main.go  Codex Feishu Bridge 命令行入口
```

## 开发检查

- `make check` 检查 Go 格式、执行 `go vet` 和带竞态检测的测试。竞态检测需要支持 cgo 的开发环境。
- `go test ./...` 运行当前系统适用的测试。Windows 的无窗口启动与进程退出测试需要在 Windows 上运行。
- `make build` 构建本机程序。按[使用指南](usage.md)准备打包工具后，`make release` 在 `dist/release/` 生成 Ubuntu 和 Windows x64 安装包，不会自动发布。
- 新增、移动或删除文件后，用 `git ls-files` 核对这份目录清单，并更新相关的安装与打包路径。

组织方式参考 [Go 模块布局指南](https://go.dev/doc/modules/layout) 和 [Google Go 最佳实践](https://google.github.io/styleguide/go/best-practices#package-size)。本项目保留根目录入口，按职责划分内部包。
