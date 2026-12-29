// Command cdx-desktop is the native CDX desktop application built with Viva.
// It ensures the cdx daemon is running and then drives the whole UI over the
// daemon's HTTP + SSE protocol (see desktop/cdxclient).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui/desktop"

	dapp "github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/cdxclient"
	"github.com/yujinping/cdx/desktop/platform"
	appui "github.com/yujinping/cdx/desktop/ui"
)

var version = "dev"

type cliAction int

const (
	actRun cliAction = iota
	actVersion
	actHelp
)

const usageText = `用法:
  cdx-desktop            启动 CDX 桌面窗口（自动确保 cdx 服务在跑）
  cdx-desktop --version  打印版本
  cdx-desktop --help     打印本用法

环境变量:
  CDX_BIN         指定 cdx 可执行文件路径（默认依次：同目录 cdx → PATH）
  CDX_STATE_DIR   状态目录（同 cdx，默认 ~/.codex-web）
  CDX_URL         直接指向已运行的守护进程（http://127.0.0.1:<port>/?token=…）
  CDX_BASE/CDX_TOKEN  同上，分开给
  CDX_DESKTOP_CONFIG  桌面端本地配置文件路径（主题/窗口/侧栏宽度）
`

func parseArgs(args []string) (cliAction, error) {
	fs := flag.NewFlagSet("cdx-desktop", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	showVersion := fs.Bool("version", false, "")
	showHelp := fs.Bool("help", false, "")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return actHelp, nil
		}
		return actRun, err
	}
	if fs.NArg() > 0 {
		return actRun, fmt.Errorf("未知参数 %q", fs.Arg(0))
	}
	if *showVersion {
		return actVersion, nil
	}
	if *showHelp {
		return actHelp, nil
	}
	return actRun, nil
}

func main() {
	action, err := parseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "cdx-desktop: %v\n\n%s", err, usageText)
		os.Exit(2)
	}
	switch action {
	case actVersion:
		fmt.Println("cdx-desktop " + version)
		return
	case actHelp:
		fmt.Print(usageText)
		return
	}

	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "cdx-desktop: "+err.Error())
		os.Exit(1)
	}
}

// run connects to the daemon (starting it when needed) and opens the window.
func run() error {
	deps := platform.DefaultDeps()
	ep, ok := platform.FromEnv(deps.Getenv)
	if !ok {
		var err error
		if ep, err = platform.Run(deps); err != nil {
			return err
		}
	}

	var cfgPath string
	if p, err := platform.LocalConfigPath(deps.Getenv); err == nil {
		cfgPath = p
	}
	local := platform.LoadLocalConfig(cfgPath)

	delivery := new(vapp.Delivery)
	client := cdxclient.New(ep)
	backend := client.Backend()
	state := dapp.New(backend, local)
	m := appui.New(state, backend, delivery, local)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx)

	frame := frameSaver(local)
	cfg := vapp.Config{
		Title: "CDX", Width: 1200, Height: 800, MinWidth: 640, MinHeight: 480,
		Delivery:      delivery,
		OnFrameChange: frame,
		OnCloseRequest: func(allow func()) {
			_ = local.Save()
			allow()
		},
	}
	if w := local.Window; w.Valid {
		cfg.Origin = &gfx.Point{X: float32(w.X), Y: float32(w.Y)}
		if w.W > 0 && w.H > 0 {
			cfg.Width, cfg.Height = w.W, w.H
		}
	}

	return desktop.Run(cfg, m.PageConfig())
}

// frameSaver remembers the window frame: every move or resize updates the
// in-memory config, and a write happens at most once a second while the user
// is still dragging (the window thread calls this, so no lock is needed).
func frameSaver(local *platform.LocalConfig) func(gfx.Rect) {
	last := time.Time{}
	return func(frame gfx.Rect) {
		local.Window = platform.WindowState{
			X: int(frame.X), Y: int(frame.Y), W: int(frame.Width), H: int(frame.Height), Valid: true,
		}
		if now := time.Now(); now.Sub(last) >= time.Second {
			last = now
			_ = local.Save()
		}
	}
}
