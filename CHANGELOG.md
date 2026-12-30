# Changelog

本文件记录 SigxorVpn 各版本的用户可见变更。版本号与根目录 `VERSION`、`wails.json` 的 `info.productVersion` 保持一致（`make verify` 校验）；发布新版本时先在此补写条目，再执行 `scripts/bump-version.ps1` 与 `make release`。

格式基于 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)。

## [未发布]

### 变更

- 按 BRAND-01、BRAND-03、BRAND-07 将桌面英文标识由 `SigxorQuickTrubo` 改为 `SigxorVpn`，中文显示名由「燧岚远程组网」改为「燧岚VPN」，同步 Go 模块、Wails 配置、exe 产物、窗口标题与前端界面、更新包名、User-Agent、隧道与防火墙命名、配置标记、环境变量（`SIGXORVPN_*`）与 README
- 按 BRAND-08 数据目录改为 `文档\FNSoftware\SigxorVpn`，首次启动只读导入本次改名前的旧目录 `文档\FNSoftware\SigxorQuickTrubo` 与更早的 `%LOCALAPPDATA%\quicktrubo`、`文档\FNSoftware\quicktrubo`（幂等、失败不阻塞启动、不修改或删除旧目录）；`# managed by` 配置标记写入新名并兼容识别旧标记
- 按 BRAND-05、BRAND-08 更新 NSIS 安装器：开始菜单目录 `SigxorVpn` 只创建「燧岚VPN.lnk」一个启动快捷方式，不再创建英文搜索别名快捷方式；安装与卸载清理旧标识 `SigxorQuickTrubo`、更早的 `quicktrubo`、旧显示名「燧岚远程组网」与英文别名 `Sigxor Quick Trubo` 遗留的开始菜单目录/快捷方式、桌面快捷方式、Run 值、卸载键与旧安装目录，卸载保留用户数据

### 新增

- 应用内自动更新：启动后延迟自动检查 GitHub Releases 的 `latest.json`（静态地址，不调用 GitHub API，可用 `SIGXORQUICKTRUBO_UPDATE_MANIFEST` 覆盖）；状态栏显示当前版本与「检查更新」按钮，更新弹窗展示更新说明、下载进度，支持下载校验 SHA-256 后一键重启安装
- 自研更新助手：以 `--apply-update` 第二进程运行，旧 exe 备份为 `.bak`，新版本启动写入 `update_ready` 就绪标记，30 秒看门狗未就绪自动回滚
- 发布流水线生成并上传 `latest.json` 更新清单；版本校验同时检查 `app.go` 中的 `Version` 常量
- 更新相关单元测试：清单解析与版本比较、SHA-256 校验下载、环境变量覆盖清单地址、就绪标记

### 变更

- 数据目录迁至 `文档\FNSoftware\SigxorQuickTrubo\`（`network.json`、`known_hosts.json`、`tunnels\`、`update.log`），可用环境变量 `SIGXORQUICKTRUBO_HOME` 覆盖；旧 `%LOCALAPPDATA%\quicktrubo\` 首次启动只读导入，不改动、不删除旧目录
- Windows 节点隧道配置 `wg0.conf` 改写到节点机当前用户的 `文档\FNSoftware\SigxorQuickTrubo\wg0.conf`，不再写 `%ProgramData%\quicktrubo\`
- 按 BRAND-01、BRAND-07 将桌面英文标识由 `quicktrubo` 改为 `SigxorQuickTrubo`（中文显示名「燧岚远程组网」，英文搜索别名「Sigxor Quick Trubo」），同步 Go 模块、Wails 配置、exe 产物、窗口标题与前端界面、更新包名、管道/防火墙/隧道命名与 README
- 按 BRAND-08 数据目录改为 `文档\FNSoftware\SigxorQuickTrubo`，首次启动只读导入旧目录 `%LOCALAPPDATA%\quicktrubo\` 与 `文档\FNSoftware\quicktrubo\`（幂等、失败不阻塞启动、不修改或删除旧目录）；调试环境变量改为 `SIGXORQUICKTRUBO_HOME`、`SIGXORQUICKTRUBO_UPDATE_MANIFEST`；`# managed by` 配置标记写入新名并兼容识别旧标记
- 按 BRAND-03 至 BRAND-06 新增 NSIS 安装器：安装到 `%LOCALAPPDATA%\Programs\SigxorQuickTrubo`，开始菜单目录 `SigxorQuickTrubo` 仅创建「燧岚远程组网.lnk」与「Sigxor Quick Trubo.lnk」，不创建卸载快捷方式，桌面快捷方式可选且默认不勾选；安装与卸载清理旧名 `quicktrubo` 遗留入口，卸载保留用户数据

## [2.0.0] - 2026-12-29

### 新增

- 用 Go + Wails v2 + 原生 HTML/CSS/JS 实现的 Windows 桌面组网控制台，通过 SSH 把 WireGuard 隧道下发到多台 Linux 服务器与 Windows 主机（Hub-and-Spoke）
- 服务器清单与校验条：名称、角色、公网地址、隧道 IP、内网网段、SSH 字段实时校验
- 应用配置到全部：SSH 逐台下发并实时回显「SSH → 检测 → 安装 WireGuard → 开转发 → 写 wg0.conf → 启动 → 防火墙 → 验证」步骤
- 状态检查与详情面板：解析 `wg show wg0 dump` 握手与收发量，支持从指定服务器 ping 对端
- 客户端设备：生成普通 WireGuard 客户端配置并自动在 Hub 侧补充 peer
- 本机一键接入：创建本机客户端并启动 WireGuard 隧道（触发一次 UAC 提权）
- Windows 节点：本机节点免 SSH，远程 Windows 主机经 SSH + PowerShell 安装并管理 WireGuard for Windows
- 每站可选 SNAT：关闭时保留真实源 IP，开启时对进入本站内网的隧道流量做 MASQUERADE

### 变更

- 应用与模块整体更名为 quicktrubo，仓库配置、窗口与产物名称统一
