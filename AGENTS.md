# AGENTS.md

通用规范：../设计规范/AGENTS.md（类别：桌面软件，适用 `桌面软件/` 与 `通用/`）

## 项目定位

- 应用类别：桌面软件
- 英文标识：`SigxorVpn` ｜ 中文显示名：燧岚VPN
- 形态与技术栈：Windows 桌面组网控制台（Go + Wails v2 + 原生 HTML/CSS/JS 静态前端），通过 SSH 把 WireGuard 隧道下发到 Linux 服务器与 Windows 主机（Hub-and-Spoke）
- 入口与目录：
  - `main.go` / `app.go`：Wails 入口、前端绑定与更新状态
  - `internal/model/`、`internal/wg/`：数据模型、密钥与 WireGuard 配置生成
  - `internal/sshx/`、`internal/provision/`、`internal/winexec/`：SSH、部署编排与 PowerShell 执行
  - `internal/interconnect/`、`internal/winwg/`：组网服务、本机隧道管理
  - `internal/settings/`：数据目录定位与 `network.json`、`known_hosts.json` 读写（`datadir.go`）
  - `internal/updater/`：应用内自动更新
  - `frontend/dist/`：内嵌的静态前端资源；`build/windows/installer/project.nsi`：NSIS 安装脚本
  - `docs/服务器内网互联设计方案.md`：设计方案

## 常用命令

- `make build`：Wails 构建桌面版（`build/bin/SigxorVpn.exe`）
- `make test`：运行 `go test ./...`
- `make publish`：便携 zip -> `publish/release/`
- `make package`：构建 NSIS 安装包
- `make verify`：校验 `VERSION` / `app.go` / `wails.json` / `CHANGELOG.md` 一致
- `make release`（版本递增直接执行 `scripts/bump-version.ps1`）
- 与 `Makefile`、`scripts/verify-version.ps1` 冲突时以脚本实际校验为准。

## 硬性约定

1. 品牌（`BRAND-01`、`BRAND-02`、`BRAND-03`、`BRAND-05`、`BRAND-07`、`BRAND-08`）：英文标识 `SigxorVpn`，中文显示名「燧岚VPN」；可执行文件、安装目录、开始菜单目录、注册表键、产物名统一用 `SigxorVpn`；开始菜单目录 `SigxorVpn` 只创建「燧岚VPN.lnk」一个启动快捷方式，不创建英文搜索别名与卸载快捷方式；桌面快捷方式可选且默认不勾选；安装与卸载清理旧标识 `SigxorQuickTrubo`、更早的 `quicktrubo`、旧显示名「燧岚远程组网」与英文别名遗留入口。
2. 数据目录（`DATA-01`、`DATA-05`、`DATA-06`、`DATA-07`）：`文档\FNSoftware\SigxorVpn`（Linux `~/Documents/FNSoftware/SigxorVpn`）；环境变量 `SIGXORVPN_HOME` 覆盖数据目录；首次启动只读导入旧目录 `文档\FNSoftware\SigxorQuickTrubo` 与更早的 `%LOCALAPPDATA%\quicktrubo`、`文档\FNSoftware\quicktrubo`（幂等、失败不阻塞、不修改或删除旧目录，旧隧道配置迁移为 `tunnels\SigxorVpn.conf`）；卸载保留用户数据。
3. 运行环境变量：`SIGXORVPN_HOME`、`SIGXORVPN_UPDATE_MANIFEST`。
4. 配置与命名：WireGuard 配置标记 `# managed by SigxorVpn` 并兼容识别旧标记（`SigxorQuickTrubo`、`quicktrubo`）；本机隧道名 `SigxorVpn` 并清理旧隧道 `SigxorQuickTrubo`、`quicktrubo`；防火墙规则前缀 `SigxorVpn-` 并清理旧前缀。
5. 版本号：`VERSION`、`app.go` 的 `const Version`、`wails.json` 的 `info.productVersion` 保持一致，`make verify` 校验。
6. 提交（`COMMIT-01`、`COMMIT-02`、`COMMIT-03`）：中文 `类型: 标题`，绝不添加 AI 署名。
7. 文档（`COMMIT-05`、`COMMIT-06`、`COMMIT-07`、`COMMIT-10`）：`CHANGELOG.md` 只追加 `[未发布]` 条目，不改写历史条目；改动功能同步更新 `README.md`、`docs/` 与本文件。
8. 测试：改动后运行 `go build ./...` 与 `go test ./...`；`frontend/dist/` 为仓库内静态前端源码，修改界面文字时直接更新。
