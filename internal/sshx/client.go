package sshx

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"simplevpn/internal/model"
	"simplevpn/internal/settings"
)

// Options 是建立 SSH 连接所需的参数。
type Options struct {
	Host         string
	Port         int
	User         string
	Password     string
	KeyPath      string
	SudoPassword string
}

// OptionsFromServer 从服务器配置构造 SSH 参数（不保存密码时可用 override 传入）。
func OptionsFromServer(s model.Server, overridePassword string) Options {
	pw := s.SSHPassword
	if overridePassword != "" {
		pw = overridePassword
	}
	port := s.SSHPort
	if port <= 0 {
		port = 22
	}
	return Options{
		Host:         s.SSHHost,
		Port:         port,
		User:         s.SSHUser,
		Password:     pw,
		KeyPath:      s.SSHKeyPath,
		SudoPassword: s.SudoPassword,
	}
}

// Result 是一条远程命令的执行结果。
type Result struct {
	ExitCode int
	Output   string
}

// Client 是一个到远程 Linux 服务器的 SSH 会话封装。
type Client struct {
	sudo   bool   // 当前登录用户是否非 root（需要 sudo）
	sudopw string // sudo 密码（经 stdin 传入）
	conn   *ssh.Client
}

var knownHostsMu sync.Mutex

// Dial 建立 SSH 连接。首次连接采用 TOFU（指纹写入 known_hosts.json），此后不匹配则拒绝。
func Dial(opts Options) (*Client, error) {
	if strings.TrimSpace(opts.Host) == "" {
		return nil, fmt.Errorf("SSH 地址为空")
	}
	if strings.TrimSpace(opts.User) == "" {
		return nil, fmt.Errorf("SSH 用户名为空")
	}
	port := opts.Port
	if port <= 0 {
		port = 22
	}

	var auths []ssh.AuthMethod
	if opts.KeyPath != "" {
		signer, err := loadKey(opts.KeyPath)
		if err != nil {
			return nil, err
		}
		auths = append(auths, ssh.PublicKeys(signer))
	}
	if opts.Password != "" {
		auths = append(auths, ssh.Password(opts.Password))
	}
	if len(auths) == 0 {
		return nil, fmt.Errorf("没有可用的 SSH 认证方式（请填写密码或私钥路径）")
	}

	hostKeyCallback, err := tofuCallback(opts.Host, port)
	if err != nil {
		return nil, err
	}

	cfg := &ssh.ClientConfig{
		User:            opts.User,
		Auth:            auths,
		HostKeyCallback: hostKeyCallback,
		Timeout:         10 * time.Second,
	}
	addr := net.JoinHostPort(opts.Host, fmt.Sprintf("%d", port))
	conn, err := ssh.Dial("tcp", addr, cfg)
	if err != nil {
		return nil, fmt.Errorf("SSH 连接 %s 失败: %w", addr, err)
	}

	// 判断是否需要 sudo（非 root 时）
	c := &Client{conn: conn, sudopw: opts.SudoPassword}
	out, err := c.runRaw("id -u")
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("SSH 已连接但无法执行命令: %w", err)
	}
	c.sudo = strings.TrimSpace(out) != "0"
	return c, nil
}

func loadKey(path string) (ssh.Signer, error) {
	data, err := readFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取 SSH 私钥 %s 失败: %w", path, err)
	}
	signer, err := ssh.ParsePrivateKey(data)
	if err != nil {
		return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
	}
	return signer, nil
}

// Close 关闭连接。
func (c *Client) Close() error {
	if c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

// NeedsSudo 报告当前登录用户是否为非 root。
func (c *Client) NeedsSudo() bool { return c.sudo }

// Run 以 root（必要时经 sudo -S，密码走 stdin）执行一条 shell 命令。
func (c *Client) Run(command string) (Result, error) {
	if !c.sudo {
		return c.runFull(command, nil)
	}
	return c.runFull(command, &c.sudopw)
}

// runRaw 以当前用户执行（不 sudo），用于 id -u 等探测。
func (c *Client) runRaw(command string) (string, error) {
	res, err := c.runFull(command, nil)
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", fmt.Errorf("命令退出码 %d: %s", res.ExitCode, strings.TrimSpace(res.Output))
	}
	return res.Output, nil
}

// runFull 执行命令并返回结果。sudoPw 非 nil 时通过 sudo -S 执行，密码从 stdin 传入（不进命令行）。
func (c *Client) runFull(command string, sudoPw *string) (Result, error) {
	session, err := c.conn.NewSession()
	if err != nil {
		return Result{}, fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	defer session.Close()

	// 合并 stderr 到 stdout，便于展示错误
	session.Stdout = &combinedBuf{buf: &bytes.Buffer{}}
	session.Stderr = session.Stdout
	var stdin []byte
	if sudoPw != nil {
		// sudo -S 从 stdin 读取密码；用 sh -c 包一层保证命令在 root shell 中执行
		stdin = []byte(*sudoPw + "\n")
		session.Stdin = bytes.NewReader(stdin)
		command = "sudo -S -p '' sh -c " + shellQuote(command)
	}
	err = session.Run(command)
	out := session.Stdout.(*combinedBuf).String()
	if err != nil {
		var exitErr *ssh.ExitError
		if isExitError(err, &exitErr) {
			return Result{ExitCode: exitErr.ExitStatus(), Output: out}, nil
		}
		return Result{ExitCode: -1, Output: out}, err
	}
	return Result{ExitCode: 0, Output: out}, nil
}

func isExitError(err error, target **ssh.ExitError) bool {
	if e, ok := err.(*ssh.ExitError); ok {
		*target = e
		return true
	}
	return false
}

// WriteFile 以 root 写入远端文件：内容经本地 base64 后通过 stdin 传给 `base64 -d > 路径`，再做 chmod。
// 避免引号、换行、$ 变量等转义问题，也不让内容出现在命令行里。
func (c *Client) WriteFile(path, content string, mode int) error {
	encoded := base64.StdEncoding.EncodeToString([]byte(content))
	cmd := fmt.Sprintf("mkdir -p %s && base64 -d > %s && chmod %o %s",
		shellQuote(dirOf(path)), shellQuote(path), mode, shellQuote(path))

	session, err := c.conn.NewSession()
	if err != nil {
		return fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	defer session.Close()

	var stderr bytes.Buffer
	session.Stderr = &stderr
	session.Stdin = strings.NewReader(encoded)

	if c.sudo {
		session.Stdin = strings.NewReader(c.sudopw + "\n" + encoded)
		cmd = "sudo -S -p '' sh -c " + shellQuote(cmd)
	}
	if err := session.Run(cmd); err != nil {
		return fmt.Errorf("写入 %s 失败: %v %s", path, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// ReadFile 读取远端文件内容（root 权限）。
func (c *Client) ReadFile(path string) (string, error) {
	res, err := c.Run("test -f " + shellQuote(path) + " && base64 -w0 " + shellQuote(path) + " || true")
	if err != nil {
		return "", err
	}
	out := strings.TrimSpace(res.Output)
	if out == "" {
		return "", nil
	}
	decoded, err := base64.StdEncoding.DecodeString(out)
	if err != nil {
		return "", fmt.Errorf("解码远端文件失败: %w", err)
	}
	return string(decoded), nil
}

// combinedBuf 是一个简单的并发安全缓冲（SSH 会话的 stdout/stderr 可能并发写入）。
type combinedBuf struct {
	mu  sync.Mutex
	buf *bytes.Buffer
}

func (b *combinedBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *combinedBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// shellQuote 用单引号包裹字符串，保证其作为单个 shell 参数。
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func dirOf(path string) string {
	idx := strings.LastIndex(path, "/")
	if idx <= 0 {
		return "/"
	}
	return path[:idx]
}

// knownHostsKey 返回 known_hosts 的键（host:port）。
func knownHostsKey(host string, port int) string {
	return net.JoinHostPort(host, fmt.Sprintf("%d", port))
}

// tofuCallback 返回 TOFU 主机指纹校验回调。
func tofuCallback(host string, port int) (ssh.HostKeyCallback, error) {
	key := knownHostsKey(host, port)
	return func(hostname string, remote net.Addr, keyPub ssh.PublicKey) error {
		line := fmt.Sprintf("%s %s %s", hostname, keyPub.Type(), base64.StdEncoding.EncodeToString(keyPub.Marshal()))
		knownHostsMu.Lock()
		defer knownHostsMu.Unlock()
		kh := settings.LoadKnownHosts()
		if prev, ok := kh.Entries[key]; ok {
			if prev != line {
				return fmt.Errorf("主机 %s 的 SSH 指纹已变化（可能遭到中间人攻击），已拒绝连接。若确认无误，请删除 known_hosts.json 中对应条目后重试", key)
			}
			return nil
		}
		kh.Entries[key] = line
		if err := settings.SaveKnownHosts(kh); err != nil {
			return fmt.Errorf("保存已知主机指纹失败: %w", err)
		}
		return nil
	}, nil
}
