# TokenScope

一个常驻桌面的 AI 用量面板。后台负责增量采集和设备同步，打开窗口时才启动系统 WebView。界面、静态像素吉祥物和美元费率表嵌入程序，不访问外部 CDN。

- [使用说明和配对步骤](使用说明.md)
- [Windows x64 单文件](https://github.com/z-whan/TokenScope/releases/latest/download/TokenScope.exe) · [含使用说明的压缩包](https://github.com/z-whan/TokenScope/releases/latest/download/TokenScope-Windows-x64.zip) · [SHA-256 校验值](https://github.com/z-whan/TokenScope/releases/latest/download/SHA256SUMS.txt)

在 Windows 上双击 `TokenScope.exe`，常驻后按 **Ctrl + Alt + U** 打开面板。macOS 可按下方构建步骤生成通用包，将 `TokenScope.app` 放入“应用程序”。本机构建没有 Apple Developer ID 签名和公证。

## 模块

| 文件 | 功能 |
| --- | --- |
| `parse.go`、`usage.go` | 将 Codex、Claude Code、Antigravity、Gemini CLI、OpenCode 的 JSON 日志和 API 导入记录转换为互斥的用量分量 |
| `scan.go`、`store.go` | 增量读取、压缩归档、断点恢复、事件去重和本地索引 |
| `opencode.go`、`sqlite_*.go` | 调用系统 SQLite 只读采集 OpenCode 1.x 和 2.x，支持运行中的 WAL |
| `report.go`、`pricing.go` | 按本机时区汇总、筛选、逐请求估价和计价覆盖率 |
| `quota.go`、`claude_usage.go`、`claude_hook.go` | Codex、Claude Code CLI 静默查询、Claude 桌面历史与状态栏、Antigravity 本机服务的额度快照 |
| `network.go`、`sync.go` | 可选的 Tailscale IPv4 配对、分批同步、离线缓存和撤销 |
| `api.go`、`ui/` | 仅回环地址可访问的本机 API、内嵌网页、报表和 CSV |
| `tray_windows.go`、`tray_darwin.go`、`shell.go` | Windows 通知区域、macOS 菜单栏及按需启动的原生窗口 |
| `tools/package.py` | 构建通用 Mach-O、检查可执行位与架构、打包并计算校验值 |

## 在 Windows 上重新构建

先在托盘完全退出当前程序，以免正在运行的文件被锁定。需要 PowerShell、Python 3.10+ 和可下载模块的网络。首次运行可将 Go 1.27.5 下载并校验到项目内，编译工具和缓存位于 `.work/`。

```powershell
.\build.ps1 -FetchTools
```

已有 Go 1.27.5 可直接执行 `.\build.ps1`。构建会自动准备 `go-winres v0.3.3`，校验 Go 模块，运行测试，检查 Windows 与 macOS 两个架构，再生成根目录的 Windows 可执行文件与 `dist/` 下的两个发行包。`-SkipMac` 只生成 Windows 程序。现有的图标资源可直接使用，只有重新生成图标才需要 Node.js、sharp 和 `node tools/icons.cjs`。

可选的 UI 集成测试需要 Node.js 20+、playwright-core 和 Microsoft Edge。可通过 `CHROMIUM_EXE` 指定另一份本地 Chromium。

```powershell
node tests\dashboard.cjs .\TokenScope.exe
node tests\opencode.cjs .\TokenScope.exe
```

测试使用临时的合成日志和独立配置。Go 的双机测试用两个独立的回环监听器模拟双方，没有调整真实 Tailscale 配置或访问远端。`TS_LOCAL_TEST=1` 才会运行读取当前用户日志的可选性能测试。

## 运行参数

| 选项 | 作用 |
| --- | --- |
| `--background` | 直接进入托盘或菜单栏 |
| `--data-dir PATH` | 指定配置、索引、设备缓存和导出目录 |
| `--home PATH` | 指定日志所在的用户目录，忽略环境变量覆盖 |
| `--port 0` | 让系统为本机服务分配回环端口。默认 47482，被占用时自动更换 |
| `--headless` | 只运行本地服务，适合隔离测试 |
| `--once` | 读取一次并将摘要写入标准输出。自动化验证请重定向标准输出并使用独立数据目录 |

本机管理请求须有本次运行的会话密钥。`instance.json`、`settings.json`、索引、导入、导出和 WebView 配置目录都可能含有私密信息，请勿分享或放入发行包。默认数据目录在 Windows 的 `%LOCALAPPDATA%\TokenScope` 和 macOS 的 `~/Library/Application Support/TokenScope`。两台电脑各用自己的数据目录，经过界面配对即可。

费用为标准文本 API 单价的等值估算，未计价部分保留用量。导入示例、计价来源、去重方式及限制见[使用说明](使用说明.md)。第三方依赖声明见 [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt)。
