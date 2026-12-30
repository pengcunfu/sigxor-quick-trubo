package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	stdruntime "runtime"
	"sync"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"SigxorVpn/internal/interconnect"
	"SigxorVpn/internal/model"
	"SigxorVpn/internal/settings"
	"SigxorVpn/internal/updater"
)

// Version 应用版本号（与根目录 VERSION、wails.json 同步，make verify 校验）。
const Version = "2.0.0"

// App 是暴露给前端（Wails 绑定）的应用对象。
type App struct {
	ctx         context.Context
	svc         *interconnect.Service
	mu          sync.Mutex
	busy        bool
	updateMu    sync.Mutex
	updateState UpdateState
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
	// 写入更新就绪标记：若本次启动由更新助手拉起，助手据此确认新版本启动成功。
	_ = updater.WriteReadyMarker(settings.Dir(), Version)
	// 启动后延迟自动检查更新（静默，不打断用户；有新版本通过 update-state 事件通知界面）
	go func() {
		time.Sleep(5 * time.Second)
		_, _ = a.CheckUpdate()
	}()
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
		wailsruntime.EventsEmit(ctx, name, data...)
	}
}

// quit 退出当前界面进程（自更新替换 exe 前调用）。
func (a *App) quit() {
	a.mu.Lock()
	ctx := a.ctx
	a.mu.Unlock()
	if ctx != nil {
		wailsruntime.Quit(ctx)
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

// ---------- 检查更新 / 自动更新 ----------

// UpdateState 是更新检查与下载的状态快照（暴露给前端）。
type UpdateState struct {
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version"`
	HasUpdate       bool   `json:"has_update"`
	Checking        bool   `json:"checking"`
	Downloading     bool   `json:"downloading"`
	Downloaded      bool   `json:"downloaded"`
	Progress        int    `json:"progress"`         // 下载进度 0-100，总大小未知时为 -1
	DownloadedBytes int64  `json:"downloaded_bytes"` // 已下载字节
	TotalBytes      int64  `json:"total_bytes"`      // 总字节，未知为 -1
	Notes           string `json:"notes"`
	PublishedAt     string `json:"published_at"`
	ReleaseURL      string `json:"release_url"`
	DownloadURL     string `json:"download_url"`
	SHA256          string `json:"sha256"`
	Error           string `json:"error"`
	CheckedAt       int64  `json:"checked_at"`
	StagedPath      string `json:"-"` // 已下载更新包的本地路径（不暴露给前端）
}

// GetUpdateState 返回当前更新状态（供前端初始化）。
func (a *App) GetUpdateState() UpdateState {
	a.updateMu.Lock()
	defer a.updateMu.Unlock()
	st := a.updateState
	if st.CurrentVersion == "" {
		st.CurrentVersion = Version
	}
	return st
}

func (a *App) emitUpdateState(st UpdateState) {
	a.emitEvent("update-state", st)
}

// CheckUpdate 拉取更新清单并比较版本（手动点击或启动自动检查都会调用）。
func (a *App) CheckUpdate() (UpdateState, error) {
	a.updateMu.Lock()
	if a.updateState.Checking {
		st := a.updateState
		a.updateMu.Unlock()
		return st, nil
	}
	a.updateState.Checking = true
	a.updateState.Error = ""
	a.updateState.CurrentVersion = Version
	st := a.updateState
	a.updateMu.Unlock()
	a.emitUpdateState(st)

	info, err := updater.Check(Version)

	a.updateMu.Lock()
	a.updateState.Checking = false
	a.updateState.CheckedAt = time.Now().Unix()
	if err != nil {
		a.updateState.Error = err.Error()
		st = a.updateState
		a.updateMu.Unlock()
		a.emitUpdateState(st)
		return st, err
	}
	sameVersion := a.updateState.LatestVersion == info.LatestVersion
	a.updateState.LatestVersion = info.LatestVersion
	a.updateState.HasUpdate = info.HasUpdate
	a.updateState.Notes = info.Notes
	a.updateState.PublishedAt = info.PublishedAt
	a.updateState.ReleaseURL = info.ReleaseURL
	a.updateState.DownloadURL = info.URL
	a.updateState.SHA256 = info.SHA256
	if !sameVersion || !info.HasUpdate {
		// 目标版本变化或已无更新：丢弃之前下载的暂存状态
		a.updateState.Downloaded = false
		a.updateState.Progress = 0
		a.updateState.DownloadedBytes = 0
		a.updateState.TotalBytes = 0
		a.updateState.StagedPath = ""
	}
	st = a.updateState
	a.updateMu.Unlock()
	a.emitUpdateState(st)
	return st, nil
}

// DownloadUpdate 下载最新版本安装包并做 SHA-256 校验，进度通过 update-state 事件推送。
func (a *App) DownloadUpdate() error {
	a.updateMu.Lock()
	st := a.updateState
	if st.Downloading {
		a.updateMu.Unlock()
		return errors.New("正在下载更新，请稍候")
	}
	if !st.HasUpdate || st.DownloadURL == "" || st.LatestVersion == "" {
		a.updateMu.Unlock()
		return errors.New("没有可用的更新，请先检查更新")
	}
	if st.Downloaded && st.StagedPath != "" {
		if _, err := os.Stat(st.StagedPath); err == nil {
			a.updateMu.Unlock()
			return nil
		}
	}
	if stdruntime.GOOS != "windows" {
		a.updateMu.Unlock()
		return errors.New("当前平台不支持应用内自动安装，请前往发布页下载")
	}
	a.updateState.Downloading = true
	a.updateState.Downloaded = false
	a.updateState.Progress = 0
	a.updateState.DownloadedBytes = 0
	a.updateState.TotalBytes = 0
	a.updateState.Error = ""
	a.updateState.StagedPath = ""
	a.updateMu.Unlock()
	a.emitUpdateState(a.GetUpdateState())

	name := fmt.Sprintf("SigxorVpn-%s-windows-x64.exe", st.LatestVersion)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	var lastPct = -1
	var lastEmit time.Time
	path, err := updater.Download(ctx, st.DownloadURL, st.SHA256, updater.UpdateDir(), name, func(done, total int64) {
		a.updateMu.Lock()
		a.updateState.DownloadedBytes = done
		a.updateState.TotalBytes = total
		pct := -1
		if total > 0 {
			pct = int(done * 100 / total)
			if pct > 100 {
				pct = 100
			}
			a.updateState.Progress = pct
		}
		a.updateMu.Unlock()
		// 节流：百分比变化或每 300ms 推送一次
		if pct != lastPct || time.Since(lastEmit) > 300*time.Millisecond {
			lastPct = pct
			lastEmit = time.Now()
			a.emitUpdateState(a.GetUpdateState())
		}
	})

	a.updateMu.Lock()
	a.updateState.Downloading = false
	if err != nil {
		a.updateState.Error = err.Error()
	} else {
		a.updateState.Downloaded = true
		a.updateState.Progress = 100
		a.updateState.StagedPath = path
	}
	a.updateMu.Unlock()
	a.emitUpdateState(a.GetUpdateState())
	return err
}

// InstallUpdate 退出当前进程，由内嵌更新助手替换 exe 并重启新版本（失败自动回滚）。
func (a *App) InstallUpdate() error {
	a.updateMu.Lock()
	st := a.updateState
	a.updateMu.Unlock()
	if !st.Downloaded || st.StagedPath == "" {
		return errors.New("请先下载更新")
	}
	if stdruntime.GOOS != "windows" {
		return errors.New("当前平台不支持应用内自动安装，请前往发布页下载")
	}
	err := updater.ApplySelf(updater.InstallOptions{
		NewExe:  st.StagedPath,
		DataDir: settings.Dir(),
		Version: st.LatestVersion,
		SHA256:  st.SHA256,
	})
	if err != nil {
		return err
	}
	// 给前端返回结果后退出进程，助手等待本进程退出后再替换 exe
	go func() {
		time.Sleep(400 * time.Millisecond)
		a.quit()
	}()
	return nil
}
