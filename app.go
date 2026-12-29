package main

import (
	"context"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"quicktrubo/internal/interconnect"
	"quicktrubo/internal/model"
)

// App 是暴露给前端（Wails 绑定）的应用对象。
type App struct {
	ctx  context.Context
	svc  *interconnect.Service
	mu   sync.Mutex
	busy bool
}

// NewApp 创建应用对象。注意：这里不能做磁盘读写，
// wails build 生成绑定时会执行一次 main()/NewApp()。
func NewApp() *App {
	return &App{}
}

// service 返回已初始化的组网服务（未启动时调用会触发启动流程）。
func (a *App) service() *interconnect.Service {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.svc == nil {
		a.svc = interconnect.NewService()
		a.svc.OnStep = func(ev interconnect.StepEvent) {
			a.emitEvent("apply", ev)
		}
		a.svc.OnProgress = func(percent float64, message string) {
			a.emitEvent("progress", ProgressPayload{Percent: percent, Message: message})
		}
		a.svc.OnStatus = func(st model.ServerStatus) {
			a.emitEvent("server-status", st)
		}
		a.svc.OnText = func(message string) {
			a.emitEvent("status", message)
		}
	}
	return a.svc
}

// startup 在 Wails 启动时调用：提前初始化服务（加载组网配置）。
func (a *App) startup(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	a.mu.Unlock()
	a.service()
}

// shutdown 在应用退出时调用。
func (a *App) shutdown(ctx context.Context) {
	a.mu.Lock()
	svc := a.svc
	a.mu.Unlock()
	_ = svc
}

// StatePayload 是前端初始化/刷新所需的完整状态。
type StatePayload struct {
	Network  model.Network           `json:"network"`
	Statuses []model.ServerStatus    `json:"statuses"`
	Issues   []model.ValidationIssue `json:"issues"`
}

// ProgressPayload 是进度事件载荷。
type ProgressPayload struct {
	Percent float64 `json:"percent"`
	Message string  `json:"message"`
}

func (a *App) emitEvent(name string, data ...interface{}) {
	a.mu.Lock()
	ctx := a.ctx
	a.mu.Unlock()
	if ctx != nil {
		runtime.EventsEmit(ctx, name, data...)
	}
}

// GetState 返回组网配置、运行态与校验结果。
func (a *App) GetState() StatePayload {
	svc := a.service()
	return StatePayload{
		Network:  svc.Network(),
		Statuses: svc.Statuses(),
		Issues:   svc.Issues(),
	}
}

// SaveNetworkMeta 保存组网名称与隧道网段。
func (a *App) SaveNetworkMeta(name, tunnelCIDR string) (StatePayload, error) {
	svc := a.service()
	if err := svc.SaveNetworkMeta(name, tunnelCIDR); err != nil {
		return StatePayload{}, err
	}
	return a.GetState(), nil
}

// SaveServer 新增或更新一台服务器，返回最新状态。
func (a *App) SaveServer(draft model.Server) (StatePayload, error) {
	svc := a.service()
	if _, err := svc.SaveServer(draft); err != nil {
		return StatePayload{}, err
	}
	return a.GetState(), nil
}

// DeleteServer 删除一台服务器。
func (a *App) DeleteServer(id string) (StatePayload, error) {
	svc := a.service()
	if err := svc.DeleteServer(id); err != nil {
		return StatePayload{}, err
	}
	return a.GetState(), nil
}

// SaveClient 新增或更新一个客户端设备。
func (a *App) SaveClient(draft model.ClientDevice) (StatePayload, error) {
	svc := a.service()
	if _, err := svc.SaveClient(draft); err != nil {
		return StatePayload{}, err
	}
	return a.GetState(), nil
}

// DeleteClient 删除一个客户端设备。
func (a *App) DeleteClient(id string) (StatePayload, error) {
	svc := a.service()
	if err := svc.DeleteClient(id); err != nil {
		return StatePayload{}, err
	}
	return a.GetState(), nil
}

// AutoAssignIPs 为缺少隧道 IP 的条目分配地址。
func (a *App) AutoAssignIPs() (StatePayload, error) {
	svc := a.service()
	if err := svc.AutoAssignIPs(); err != nil {
		return StatePayload{}, err
	}
	return a.GetState(), nil
}

// PreviewConfig 返回某台服务器的 wg0.conf 文本。
func (a *App) PreviewConfig(serverID string) (string, error) {
	return a.service().PreviewConfig(serverID)
}

// ExportClientConfig 生成客户端设备的 WireGuard 配置文本。
func (a *App) ExportClientConfig(clientID string) (string, error) {
	return a.service().ExportClientConfig(clientID)
}

// ApplyAll 应用配置到全部服务器（Hub 先、Spoke 后）。
func (a *App) ApplyAll(opts interconnect.ApplyOptions) ([]interconnect.ApplyResult, error) {
	return a.service().ApplyAll(opts)
}

// ApplyServer 应用配置到单台服务器。
func (a *App) ApplyServer(serverID string, opts interconnect.ApplyOptions) error {
	return a.service().ApplyServer(serverID, opts)
}

// CheckStatus 采集全部服务器的隧道状态。
func (a *App) CheckStatus(opts interconnect.ApplyOptions) ([]model.ServerStatus, error) {
	return a.service().CheckStatus(opts), nil
}

// Ping 从指定服务器向目标地址发起 ping 探针。
func (a *App) Ping(serverID, target, password string) (model.PingResult, error) {
	return a.service().Ping(serverID, target, password)
}

// GetLocalStatus 返回本机 Windows 客户端隧道状态。
func (a *App) GetLocalStatus() model.LocalStatus {
	return a.service().LocalStatus()
}

// ConnectLocal 把本机 Windows 接入组网（必要时自动创建本机客户端并触发 UAC 提权）。
func (a *App) ConnectLocal() (model.LocalStatus, error) {
	st, err := a.service().ConnectLocal()
	if err == nil {
		a.emitEvent("status", "本机已接入组网")
	}
	return st, err
}

// DisconnectLocal 断开本机 Windows 的 WireGuard 隧道。
func (a *App) DisconnectLocal() (model.LocalStatus, error) {
	st, err := a.service().DisconnectLocal()
	if err == nil {
		a.emitEvent("status", "本机已断开组网")
	}
	return st, err
}
