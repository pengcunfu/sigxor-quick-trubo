# quicktrubo

用 Go + Wails v2 + 原生 HTML/CSS/JS 开发的 Windows 桌面组网控制台：通过 SSH 把 **WireGuard** 隧道下发到多台 Linux 服务器与 Windows 主机，
把分散的服务器及其背后的内网网段打通（Hub-and-Spoke，至少一台节点有公网 IP）；同时支持把这台 Windows 电脑一键接入组网。

> 定位：**内网互联**（site-to-site + 本机接入），不是访问外网的代理客户端。
> 设计文档见 `docs/服务器内网互联设计方案.md`。

## 工作方式

```
                 ┌────────────────────────────┐
                 │  Hub  203.0.113.1 (公网IP)  │
                 │  wg0: 10.99.0.1/24 :51820  │
                 │  内网 10.10.0.0/16         │
                 └───────┬──────────┬─────────┘
         主动外连 :51820 │          │ 主动外连 :51820
        ┌────────────────┴───┐  ┌───┴────────────────┐
        │ Spoke A  wg0:.2    │  │ Spoke B  wg0:.3    │
        │ 内网 10.20.0.0/16  │  │ 内网 10.30.0.0/16  │
        └────────────────────┘  └────────────────────┘
```

- 只有 Hub 需要开放入站 UDP 51820（云安全组人工放行 + 程序自动处理本机防火墙）；Spoke 主动外连，可在 NAT 后。
- 每台服务器分配隧道 IP 互访；各站内网网段写入对端 `AllowedIPs`，由 wg-quick 自动生成路由。
- 每站可选 `SNAT`：关闭时保留真实源 IP（需在局域网路由器加一条 `远端网段 via 服务器局域网IP` 的静态路由）；
  开启时对进入本站内网的隧道流量做 MASQUERADE（免改路由器，代价是丢失真实源 IP）。
- 桌面端生成 X25519 密钥对与每个 Hub↔Spoke 的 PSK，配置带 `# managed by quicktrubo` 标记，已有他人 `wg0.conf` 不自动覆盖。
- **Windows 节点**：服务器编辑弹窗中把「节点系统」设为 Windows，或勾选「本机节点」直接使用运行控制台的这台 Windows 电脑。
  Windows 节点通过 WireGuard for Windows 运行（`wireguard.exe /installtunnelservice`），由程序经 PowerShell 完成安装、写配置、启动、
  开启 IP 转发（`IPEnableRouter` + `RemoteAccess` 服务）与防火墙放行；远程 Windows 主机复用 SSH（需开启 OpenSSH Server 且为管理员）。
- **本机一键接入**：在「本机接入」区域点击「一键接入」，自动创建本机客户端（分配隧道 IP 与密钥）并启动 WireGuard 隧道，
  把当前 Windows 电脑接入全部服务器内网；需要本机已安装 WireGuard for Windows，操作会触发一次 UAC 提权。

## 界面功能

- **服务器清单**：名称 / 角色（Hub/Spoke）/ 公网地址 / 隧道 IP / 内网网段 / SSH / 状态
- **校验条**：恰好一个 Hub、网段不重叠、隧道 IP 合法且不重复、SSH 字段完整等实时校验
- **应用配置到全部**：SSH 逐台下发，步骤 `SSH → 检测 → 安装 WireGuard → 开转发 → 写 wg0.conf → 启动 → 防火墙 → 验证`，步骤进度与 stderr 实时回显
- **检查状态**：`wg show wg0 dump` 解析握手/收发量，Hub 视角判断在线，探针 ping
- **详情面板**：握手时间、收发字节、Peer 数、wg0.conf 预览、从指定服务器发 ping
- **客户端设备**：生成普通 WireGuard 客户端 `.conf`（笔记本直接接入全部内网），Hub 侧自动包含对应 peer
- **本机接入**：本机 Windows 一键连接/断开 WireGuard 隧道并显示连接、网卡与握手状态
- **Windows 节点**：Windows 主机可作为 Hub / Spoke 参与组网（本机节点免 SSH；远程 Windows 走 SSH + PowerShell）

## 目录结构

```
.
├── main.go                  # Wails 应用入口（窗口配置、绑定注册）
├── app.go                   # 暴露给前端的绑定方法（Wails Bind）与事件派发
├── app_test.go              # 应用层端到端测试
├── wails.json               # Wails 项目配置
├── frontend/dist/           # 内嵌到 exe 的前端静态资源（index.html / styles.css / app.js）
├── internal/
│   ├── model/               # Server / Network / ClientDevice / ServerStatus / ValidationIssue
│   ├── wg/                  # 密钥生成（X25519）、Hub/Spoke/客户端配置生成、校验与自动分配
│   ├── sshx/                # SSH 客户端封装（密码/私钥、TOFU 指纹、sudo -S、base64 写文件）
│   ├── provision/           # 部署步骤编排（探测/安装/转发/配置/启动/防火墙/验证）与输出解析
│   ├── interconnect/        # Service：服务器 CRUD、自动分配、ApplyAll/ApplyOne、CheckStatus、Ping、导出、本机接入
│   ├── winexec/             # 本机 Windows PowerShell 执行与 UAC 提权、WireGuard 安装探测
│   ├── winwg/               # 本机 WireGuard for Windows 隧道管理（安装/卸载/状态）
│   └── settings/            # network.json、known_hosts.json 读写（%LOCALAPPDATA%\quicktrubo）
├── build/                   # Wails 构建资源（图标、manifest、版本信息）
└── docs/                    # 设计方案
```

## 构建

需要 Go 1.25+、Wails CLI v2.15（`go install github.com/wailsapp/wails/v2/cmd/wails@v2.15.0`）。
无需 Node/CGO；前端为纯静态文件，直接嵌入二进制。

```bash
wails build            # 生产构建 → build/bin/quicktrubo.exe
wails build -debug     # 带 DevTools 的调试构建
go test ./...          # 运行全部单元测试
```

> `wails build` 默认会先清空 `build/bin`，请确保 quicktrubo.exe 未在运行。

## 运行数据

- 组网配置：`%LOCALAPPDATA%\quicktrubo\network.json`（含密钥，权限 0600）
- SSH 已知主机指纹：`%LOCALAPPDATA%\quicktrubo\known_hosts.json`
- 本机接入隧道配置：`%LOCALAPPDATA%\quicktrubo\tunnels\quicktrubo.conf`
- 本机 / 远程 Windows 节点隧道配置：`%ProgramData%\quicktrubo\wg0.conf`

## 使用步骤

1. 点击「添加服务器」：先添加一台有公网 IP 的 **Hub**（填 SSH 地址/用户/密码、内网网段），再添加若干 **Spoke**。
   隧道 IP、密钥、PSK 留空会自动生成；SSH 密码留空时在应用前弹窗输入。
2. 在 Hub 的云安全组放行 UDP 51820（Spoke 无需入站）。
3. 点击「应用配置到全部」：先 Hub 后 Spoke，弹窗实时显示每台每步的结果与日志。
4. 点击「检查状态」查看握手是否活跃；可在详情面板 ping 对端隧道 IP 或内网 IP。
5. 可选：在「客户端设备」添加笔记本，导出 `.conf` 直接导入 WireGuard 客户端接入全部内网。
6. 可选（本机接入）：点击「本机接入」区域的「一键接入」，按提示确认 UAC，把当前 Windows 电脑接入全部内网；
   首次使用前请先安装 [WireGuard for Windows](https://www.wireguard.com/install/)，并确保 Hub 已应用包含本机客户端 peer 的配置。
7. 可选（Windows 节点）：添加服务器时「节点系统」选 Windows（远程需 Windows OpenSSH + 管理员账号），或勾选「本机节点」
   把当前 Windows 电脑作为 Hub/Spoke 加入组网；本机节点应用时会触发 UAC 提权。Windows 节点暂不支持 SNAT。

## 许可证

本项目采用 [Apache License 2.0](LICENSE) 开源，版权归属 pengcunfu；版权与第三方归属声明见 [NOTICE](NOTICE)。
