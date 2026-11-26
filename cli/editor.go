package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"moetcha/core"
	"moetcha/editor"
	editorweb "moetcha/editor/web"
	httptransport "moetcha/transport/http"
)

func runEditor(args []string) int {
	fs := flag.NewFlagSet("editor", flag.ContinueOnError)
	envFile := fs.String("env-file", defaultEnvFile, "指定 .env 文件路径")
	host := fs.String("host", "", "覆盖 EDITOR_HOST")
	port := fs.String("port", "", "覆盖 EDITOR_PORT（0 表示由系统分配空闲端口）")
	token := fs.String("token", "", "覆盖 EDITOR_TOKEN")
	packsDir := fs.String("packs-dir", "", "覆盖 PACKS_DIR")
	logLevel := fs.String("log-level", "", "覆盖 LOG_LEVEL")
	open := fs.Bool("open", false, "启动后自动用默认浏览器打开编辑器")
	var sets multiFlag
	fs.Var(&sets, "set", "覆盖任意配置项，形如 KEY=VALUE，可重复")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "用法：moetcha editor [选项]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}

	overrides, err := parseSetFlags(sets)
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误：%v\n", err)
		return 2
	}
	overrides = withOverride(overrides, "EDITOR_HOST", *host)
	overrides = withOverride(overrides, "EDITOR_PORT", *port)
	overrides = withOverride(overrides, "EDITOR_TOKEN", *token)
	overrides = withOverride(overrides, "PACKS_DIR", *packsDir)
	overrides = withOverride(overrides, "LOG_LEVEL", *logLevel)

	cfg, _, err := loadConfig(*envFile, flagWasSet(fs, "env-file"), overrides, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if err := core.ValidateConfig(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "配置校验失败：%v\n", err)
		return 1
	}
	core.InitLogger(cfg.LogLevel)
	return serveEditor(cfg, *open)
}

// serveEditor 启动编辑器进程。它不创建 SQLite、不注册验证码端点，
// 与 serve 是两个互不影响的进程。
func serveEditor(config core.Config, openBrowser bool) int {
	bindHost := strings.TrimSpace(config.Editor.Host)
	if bindHost == "" {
		// 空值按最保守的方式理解：只监听本机回环，避免把文件写入能力暴露到网络。
		bindHost = "127.0.0.1"
	}
	token := strings.TrimSpace(config.Editor.Token)
	if !isLoopbackHost(bindHost) && token == "" {
		fmt.Fprintf(os.Stderr, "%s EDITOR_HOST=%s 不是回环地址，但 EDITOR_TOKEN 为空。\n",
			errStyle.red(glyphs.fail), bindHost)
		fmt.Fprintln(os.Stderr, "  绑定非本机地址时请设置 EDITOR_TOKEN，或改回 127.0.0.1。")
		return 1
	}

	store, err := editor.NewStore(editor.Options{
		Root:           config.PacksDir,
		ThumbDir:       editorThumbDir(config.PacksDir),
		MaxUploadBytes: int64(config.Editor.MaxUploadMB) << 20,
		MaxPixels:      config.Service.MaxSourceImagePixels,
		WebPQuality:    config.Render.Quality,
		WebPMethod:     0,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s 初始化素材包仓储失败：%v\n", errStyle.red(glyphs.fail), err)
		return 1
	}

	preview := editor.NewPreview(store, editor.PreviewConfig{
		Render:          config.Render,
		TTL:             config.Service.TTL,
		Difficulty:      config.Service.Difficulty,
		MaxAttempts:     config.Service.MaxAttempts,
		MaxSourcePixels: config.Service.MaxSourceImagePixels,
		GridWebPMethod:  config.Service.GridWebPMethod,
	})

	assets, err := editorAssets()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s %v。\n", errStyle.red(glyphs.fail), err)
		fmt.Fprintln(os.Stderr, "  先执行 go generate ./editor/web，再用 -tags webassets 重新编译。")
		return 1
	}

	// 编辑器也是对外 HTTP 服务，启动时不打印 gin 的调试路由表。
	httptransport.SetReleaseMode()
	router := httptransport.NewEditorRouter(httptransport.EditorRouterConfig{
		Store:          store,
		Preview:        preview,
		Assets:         assets,
		Token:          token,
		Version:        Version,
		Difficulty:     string(config.Service.Difficulty),
		MaxUploadBytes: int64(config.Editor.MaxUploadMB) << 20,
	})

	addr := net.JoinHostPort(bindHost, config.Editor.Port)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s 无法监听 %s：%v\n", errStyle.red(glyphs.fail), addr, err)
		if isAddrInUse(err) {
			fmt.Fprintf(os.Stderr,
				"  端口 %s 已被占用。换一个端口：--port <端口>；或 --port 0 由系统分配空闲端口。\n",
				config.Editor.Port)
		}
		return 1
	}
	defer listener.Close()

	actualPort := config.Editor.Port
	if tcpAddr, ok := listener.Addr().(*net.TCPAddr); ok {
		actualPort = strconv.Itoa(tcpAddr.Port)
	}
	displayURL := "http://" + net.JoinHostPort(displayHost(bindHost), actualPort)

	packs, _ := store.List()
	gridCount, clickCount := 0, 0
	for _, p := range packs {
		gridCount += p.GridImages
		clickCount += p.ClickImages
	}
	fmt.Printf("  %s %d 个（Grid %d 图 / Click %d 图）\n", pad("素材包", 6), len(packs), gridCount, clickCount)
	fmt.Printf("  %s %s\n", pad("目录", 6), store.Root())
	fmt.Printf("  %s %s\n", pad("难度", 6), config.Service.Difficulty)
	fmt.Printf("  %s http://%s:%s\n", pad("监听", 6), bindHost, actualPort)
	if token != "" {
		fmt.Printf("  %s 已启用（请求需带 X-Editor-Token）\n", pad("令牌", 6))
	} else {
		fmt.Printf("  %s 未启用（仅本机可访问）\n", pad("令牌", 6))
	}
	fmt.Println(outStyle.green(glyphs.ok) + " 编辑器已就绪  " + glyphs.arrow + " " + displayURL)
	fmt.Println("  保存后需在 serve 控制台执行 reload（或重启 serve）才生效。")

	if openBrowser {
		if err := openInBrowser(displayURL); err != nil {
			fmt.Fprintf(os.Stderr, "%s 无法自动打开浏览器：%v\n", errStyle.yellow(glyphs.warn), err)
		}
	}

	srv := &http.Server{Handler: router.Engine}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(listener) }()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "%s 编辑器启动失败：%v\n", errStyle.red(glyphs.fail), err)
			return 1
		}
	case <-sigCh:
		fmt.Fprintf(os.Stderr, "\n%s 收到退出信号，正在关闭编辑器…\n", errStyle.yellow(glyphs.warn))
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "%s 关闭超时：%v\n", errStyle.red(glyphs.fail), err)
		}
	}
	return 0
}

// isAddrInUse 判断监听失败是否因为端口被占用。
// Windows 的 WSAEADDRINUSE 是 10048，与 syscall.EADDRINUSE 的合成值不同，两个都要比。
func isAddrInUse(err error) bool {
	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return int(errno) == 10048
	}
	return false
}

// editorAssets 返回嵌入的前端产物根目录。
func editorAssets() (fs.FS, error) {
	return editorweb.Assets()
}

// editorThumbDir 返回缩略图缓存目录：系统缓存目录下，按 PACKS_DIR 再分一层，
// 不同素材库的缓存互不混用。
func editorThumbDir(packsDir string) string {
	base, err := os.UserCacheDir()
	if err != nil || strings.TrimSpace(base) == "" {
		return ""
	}
	abs, err := filepath.Abs(packsDir)
	if err != nil {
		abs = packsDir
	}
	key, err := filepath.Abs(abs)
	if err != nil {
		key = abs
	}
	return filepath.Join(base, "moetcha", "editor-thumbs", sanitizeCacheKey(key))
}

// sanitizeCacheKey 把任意路径压成一个安全的目录名。
func sanitizeCacheKey(p string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(p) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if len(out) > 64 {
		out = out[len(out)-64:]
	}
	if out == "" {
		out = "packs"
	}
	return out
}

func isLoopbackHost(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" || host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback()
}

// displayHost 把通配地址换成可直接访问的地址。
func displayHost(host string) string {
	switch strings.TrimSpace(host) {
	case "", "0.0.0.0":
		return "127.0.0.1"
	case "::", "[::]":
		return "::1"
	default:
		return host
	}
}

// openInBrowser 用系统默认浏览器打开地址；失败只提示，不影响服务。
func openInBrowser(url string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		return exec.Command("open", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}
