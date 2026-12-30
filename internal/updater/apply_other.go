//go:build !windows

package updater

import (
	"errors"
	"fmt"
	"os"
)

// InstallOptions 描述一次自更新安装。
type InstallOptions struct {
	NewExe  string // 已下载并通过校验的新可执行文件
	DataDir string // 数据目录（Windows 助手写日志与就绪标记）
	Version string // 目标版本
	SHA256  string // 目标文件 SHA-256
}

// IsApplyHelper 判断命令行参数是否请求以更新助手模式运行。
func IsApplyHelper(args []string) bool {
	for _, a := range args {
		if a == "--apply-update" {
			return true
		}
	}
	return false
}

// RunApplyHelper 非 Windows 平台不使用助手进程。
func RunApplyHelper(args []string) int {
	fmt.Fprintln(os.Stderr, "当前平台不使用更新助手")
	return 1
}

// ApplySelf 非 Windows 平台不支持应用内自动安装。
func ApplySelf(opts InstallOptions) error {
	return errors.New("当前平台不支持应用内自动安装，请前往发布页下载")
}
