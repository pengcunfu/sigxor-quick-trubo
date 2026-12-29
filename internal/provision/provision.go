package provision

import (
	"fmt"
	"strings"

	"quicktrubo/internal/model"
	"quicktrubo/internal/sshx"
	"quicktrubo/internal/wg"
)

// Step 是部署流程中的一个步骤。
type Step struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

// StepKeys 是部署步骤的顺序定义。
var StepKeys = []Step{
	{Key: "ssh", Title: "连接 SSH"},
	{Key: "detect", Title: "检测环境"},
	{Key: "install", Title: "安装 WireGuard"},
	{Key: "sysctl", Title: "开启内核转发"},
	{Key: "config", Title: "写入 wg0.conf"},
	{Key: "up", Title: "启动隧道"},
	{Key: "firewall", Title: "配置防火墙"},
	{Key: "verify", Title: "验证"},
}

// StepCallback 报告步骤状态。state: running | ok | failed | skipped
type StepCallback func(serverID, stepKey, state, message, log string)

// Plan 是单台服务器的部署命令计划（用于 dry-run 预览）。
type Plan struct {
	ServerID string
	Steps    []Step
	// 附带的文件内容（dry-run 预览用）
	SysctlConf string
	WGConfig   string
}

// BuildCommandPlan 生成部署命令计划（不连接服务器，供 dry-run / 审查）。
func BuildCommandPlan(net *model.Network, srv *model.Server) (*Plan, error) {
	cfg, err := wg.BuildServerConfig(net, srv)
	if err != nil {
		return nil, err
	}
	return &Plan{
		ServerID:   srv.ID,
		Steps:      StepKeys,
		SysctlConf: SysctlConf,
		WGConfig:   cfg,
	}, nil
}

// Deploy 对一台服务器执行完整部署流程（幂等）。每一步的结果通过 cb 回调。
func Deploy(net *model.Network, srv *model.Server, passwordOverride string, cb StepCallback) error {
	if srv.IsWindows() {
		return deployWindows(net, srv, passwordOverride, cb)
	}
	report := func(key, state, msg, log string) {
		if cb != nil {
			cb(srv.ID, key, state, msg, log)
		}
	}

	// 预先生成配置，配置错误无需连 SSH 就能发现
	cfgText, err := wg.BuildServerConfig(net, srv)
	if err != nil {
		report("config", "failed", "配置生成失败", err.Error())
		return err
	}

	report("ssh", "running", "正在连接 SSH...", "")
	client, err := sshx.Dial(sshx.OptionsFromServer(*srv, passwordOverride))
	if err != nil {
		report("ssh", "failed", "SSH 连接失败", err.Error())
		return err
	}
	defer client.Close()
	report("ssh", "ok", "SSH 已连接", "")

	// 检测
	report("detect", "running", "正在检测环境...", "")
	res, err := client.Run(DetectScript)
	if err != nil || res.ExitCode != 0 {
		msg := "检测失败"
		log := ""
		if err != nil {
			log = err.Error()
		} else {
			log = res.Output
		}
		report("detect", "failed", msg, log)
		if err != nil {
			return err
		}
		return fmt.Errorf("检测脚本退出码 %d: %s", res.ExitCode, strings.TrimSpace(log))
	}
	info := ParseDetect(res.Output)
	if info.OS != "Linux" {
		report("detect", "failed", "目标不是 Linux", "uname -s = "+info.OS)
		return fmt.Errorf("仅支持 Linux 服务器，目标系统为 %q", info.OS)
	}
	report("detect", "ok", "Linux · 包管理器 "+orNone(info.PkgManager)+" · 网卡 "+orNone(info.DefaultIface), res.Output)

	// 已有他人配置时拒绝覆盖
	if info.HasWGConf && !info.Managed {
		report("config", "failed", "目标已存在非本程序管理的 wg0.conf",
			"/etc/wireguard/wg0.conf 已存在且不带 quicktrubo 标记，为避免覆盖已有隧道已中止。请先备份/移除后重试。")
		return fmt.Errorf("目标 %s 已存在非本程序管理的 /etc/wireguard/wg0.conf", srv.SSHHost)
	}

	// 安装
	if info.HasWG && info.HasWgQuick {
		report("install", "skipped", "WireGuard 已安装", "")
	} else {
		report("install", "running", "正在安装 WireGuard...", "")
		installCmd, err := InstallCommand(info.PkgManager)
		if err != nil {
			report("install", "failed", "无法安装 WireGuard", err.Error())
			return err
		}
		res, err := client.Run(installCmd)
		if err != nil || res.ExitCode != 0 {
			log := res.Output
			if err != nil {
				log = err.Error()
			}
			report("install", "failed", "安装 WireGuard 失败", log)
			if err != nil {
				return err
			}
			return fmt.Errorf("安装 WireGuard 失败: %s", strings.TrimSpace(log))
		}
		// 尝试加载内核模块
		if modRes, err := client.Run("modprobe wireguard 2>&1 || true"); err == nil && modRes.Output != "" {
			_ = modRes
		}
		report("install", "ok", "WireGuard 已安装", res.Output)
	}

	// sysctl
	report("sysctl", "running", "正在开启内核转发...", "")
	if err := client.WriteFile("/etc/sysctl.d/99-quicktrubo.conf", SysctlConf, 0o644); err != nil {
		report("sysctl", "failed", "写入 sysctl 配置失败", err.Error())
		return err
	}
	if res, err := client.Run("sysctl -p /etc/sysctl.d/99-quicktrubo.conf 2>&1 || sysctl -w net.ipv4.ip_forward=1"); err != nil || res.ExitCode != 0 {
		log := res.Output
		if err != nil {
			log = err.Error()
		}
		report("sysctl", "failed", "开启内核转发失败", log)
		if err != nil {
			return err
		}
		return fmt.Errorf("开启内核转发失败: %s", strings.TrimSpace(log))
	}
	report("sysctl", "ok", "net.ipv4.ip_forward=1", "")

	// 写配置
	report("config", "running", "正在写入 /etc/wireguard/wg0.conf...", "")
	if err := client.WriteFile("/etc/wireguard/wg0.conf", cfgText, 0o600); err != nil {
		report("config", "failed", "写入 wg0.conf 失败", err.Error())
		return err
	}
	report("config", "ok", "wg0.conf 已写入（0600）", "")

	// 启动
	report("up", "running", "正在启动隧道...", "")
	res, err = client.Run(UpCommand(info.HasSystemd))
	if err != nil || res.ExitCode != 0 {
		log := res.Output
		if err != nil {
			log = err.Error()
		}
		report("up", "failed", "启动隧道失败", log)
		if err != nil {
			return err
		}
		return fmt.Errorf("启动隧道失败: %s", strings.TrimSpace(log))
	}
	report("up", "ok", "隧道已启动", "")

	// 防火墙
	report("firewall", "running", "正在配置防火墙...", "")
	fwLog, err := configureFirewall(client, srv, info)
	if err != nil {
		report("firewall", "failed", "防火墙配置失败", fwLog+"\n"+err.Error())
		return err
	}
	if strings.TrimSpace(fwLog) == "" {
		fwLog = "未检测到活跃的 ufw/firewalld，跳过（FORWARD 规则已由 wg-quick PostUp 写入 iptables）"
	}
	report("firewall", "ok", "防火墙已处理", fwLog)

	// 验证
	report("verify", "running", "正在验证隧道...", "")
	if res, err := client.Run(VerifyCommand(srv.TunnelIP)); err != nil || res.ExitCode != 0 {
		log := res.Output
		if err != nil {
			log = err.Error()
		}
		report("verify", "failed", "隧道接口验证失败", log+"\n"+tryRun(client, "wg show wg0; ip -4 addr show wg0; journalctl -u wg-quick@wg0 -n 20 --no-pager 2>/dev/null || true"))
		if err != nil {
			return err
		}
		return fmt.Errorf("隧道接口验证失败：%s", strings.TrimSpace(log))
	}
	report("verify", "ok", "wg0 已就绪，地址 "+srv.TunnelIP, "")
	return nil
}

// configureFirewall 按活跃的防火墙配置放行；两者都无则返回空日志。
func configureFirewall(client *sshx.Client, srv *model.Server, info HostInfo) (string, error) {
	var logs []string
	if info.UfwActive {
		cmds := []string{"ufw route allow in on wg0", "ufw route allow out on wg0"}
		if srv.Role == model.RoleHub {
			cmds = append([]string{fmt.Sprintf("ufw allow %d/udp", effectiveWGPort(srv))}, cmds...)
		}
		for _, c := range cmds {
			res, err := client.Run(c)
			logs = append(logs, "$ "+c+"\n"+strings.TrimSpace(res.Output))
			if err != nil || res.ExitCode != 0 {
				return strings.Join(logs, "\n"), fmt.Errorf("ufw 命令失败: %s", c)
			}
		}
	}
	if info.FirewallD {
		if srv.Role == model.RoleHub {
			c := fmt.Sprintf("firewall-cmd --permanent --add-port=%d/udp && firewall-cmd --reload", effectiveWGPort(srv))
			res, err := client.Run(c)
			logs = append(logs, "$ "+c+"\n"+strings.TrimSpace(res.Output))
			if err != nil || res.ExitCode != 0 {
				return strings.Join(logs, "\n"), fmt.Errorf("firewalld 端口配置失败")
			}
		}
		c := "firewall-cmd --permanent --zone=trusted --add-interface=wg0; firewall-cmd --reload"
		res, err := client.Run(c)
		logs = append(logs, "$ "+c+"\n"+strings.TrimSpace(res.Output))
		if err != nil || res.ExitCode != 0 {
			return strings.Join(logs, "\n"), fmt.Errorf("firewalld 配置失败")
		}
	}
	return strings.Join(logs, "\n"), nil
}

func tryRun(client *sshx.Client, cmd string) string {
	res, err := client.Run(cmd)
	if err != nil {
		return err.Error()
	}
	return res.Output
}

func effectiveWGPort(srv *model.Server) int {
	if srv.WGPort > 0 {
		return srv.WGPort
	}
	return wg.DefaultWGPort
}

func orNone(v string) string {
	if v == "" {
		return "-"
	}
	return v
}

// Status 采集单台服务器状态（只读）。
type Status struct {
	SSHAvailable bool
	WGUp         bool
	Dump         *WGInterface
	PingOK       bool
	PingRTTMs    int
	LastError    string
}

// CollectStatus 连接服务器采集 wg0 状态；hub / 探针 IP 由调用方决定。
func CollectStatus(srv *model.Server, passwordOverride string) Status {
	if srv.IsWindows() {
		return collectStatusWindows(srv, passwordOverride)
	}
	st := Status{}
	client, err := sshx.Dial(sshx.OptionsFromServer(*srv, passwordOverride))
	if err != nil {
		st.LastError = err.Error()
		return st
	}
	defer client.Close()
	st.SSHAvailable = true

	res, err := client.Run("wg show wg0 dump 2>&1")
	if err != nil || res.ExitCode != 0 {
		st.LastError = strings.TrimSpace(res.Output)
		if err != nil {
			st.LastError = err.Error()
		}
		return st
	}
	iface, err := ParseWGDump(res.Output)
	if err != nil {
		st.LastError = err.Error()
		return st
	}
	st.Dump = iface
	st.WGUp = true

	if strings.TrimSpace(srv.ProbeIP) != "" {
		pingRes, err := client.Run(PingCommand(srv.ProbeIP, 2))
		if err == nil && pingRes.ExitCode == 0 {
			if rtt, ok := ParsePing(pingRes.Output); ok {
				st.PingOK = true
				st.PingRTTMs = rtt
			}
		}
	}
	return st
}
