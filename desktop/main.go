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
	"runtime"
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

// docsURL is what 帮助 → 快捷键与用法 opens: the usage guide is the single
// source of truth for the shortcuts and every feature the app mirrors.
const docsURL = "https://github.com/yujinping/cdx/blob/master/docs/usage.md"

// macOS runs AppKit on the main thread; viva asks the main package to lock it.
func init() { runtime.LockOSThread() }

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
  CDX_STATE_DIR   状态目录（同 cdx；默认 <配置目录>/states，通常 ~/.config/cdx/states）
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

	// One running copy: a second launch hands its arguments to the first and
	// exits. The first shows its window when the handoff arrives.
	waker := new(platform.Waker)
	claim, primary, err := platform.Acquire(os.Args[1:], func([]string) { waker.Wake() })
	if err != nil {
		fmt.Fprintln(os.Stderr, "cdx-desktop: 单实例检查失败，继续启动: "+err.Error())
	} else if !primary {
		return
	}
	defer claim.Close()

	if err := run(waker); err != nil {
		fmt.Fprintln(os.Stderr, "cdx-desktop: "+err.Error())
		os.Exit(1)
	}
}

// run connects to the daemon (starting it when needed) and opens the window.
func run(waker *platform.Waker) error {
	deps := platform.DefaultDeps()
	ep, ok := platform.FromEnv(deps.Getenv)
	var lease *platform.ServiceLease
	if !ok {
		var err error
		if ep, lease, err = platform.Run(deps); err != nil {
			return err
		}
		defer lease.Close()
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

	// chrome is the OS-level shell (title, Dock badge, notifications, menu
	// actions). It is created on the event-loop thread and used only there.
	var chrome *platform.Chrome

	frame := frameSaver(local)
	cfg := vapp.Config{
		Title: "CDX", Width: 1200, Height: 800, MinWidth: 640, MinHeight: 480,
		Delivery:      delivery,
		Web:           m.WebHost(),
		OnFrameChange: frame,
		OnCloseRequest: func(allow func()) {
			_ = local.Save()
			allow()
		},
		OnActivate: func() {
			if chrome != nil {
				chrome.SetActive(true)
			}
		},
		OnDeactivate: func() gfx.EventResult {
			if chrome != nil {
				chrome.SetActive(false)
			}
			return gfx.EventResult{}
		},
		OnMinimize: func(minimized bool) {
			if chrome != nil {
				chrome.SetMinimized(minimized)
			}
		},
	}
	if w := local.Window; w.Valid {
		cfg.Origin = &gfx.Point{X: float32(w.X), Y: float32(w.Y)}
		if w.W > 0 && w.H > 0 {
			cfg.Width, cfg.Height = w.W, w.H
		}
	}

	page := m.PageConfig()
	view := page.View
	// Every paint mirrors the model's title and attention badge onto the OS,
	// so the title bar and Dock badge follow unread state and pending approvals.
	page.View = func() {
		if chrome != nil {
			chrome.Sync(state.WindowTitle(), state.AttentionBadge())
		}
		view()
	}

	return vapp.RunApplication(func(a *vapp.Application) error {
		chrome = platform.NewChrome(a, local)
		chrome.Attach()
		chrome.OpenThread = m.OpenThread

		win, err := desktop.OpenWindow(a, cfg, page)
		if err != nil {
			return err
		}
		chrome.SetWindow(win)
		chrome.Sync(state.WindowTitle(), state.AttentionBadge())

		// A finished turn raises a system notification when the app is in the
		// background and the user turned notifications on.
		state.OnTurnCompleted = func(n dapp.CompletionNotice) {
			chrome.TurnCompleted(platform.Notice{ThreadID: n.ThreadID, Title: n.Title, Preview: n.Preview})
		}

		cmds := m.Commands()
		_ = platform.InstallMenu(a, platform.Actions{
			NewThread:        cmds.NewThread,
			ToggleSearch:     cmds.ToggleSearch,
			TogglePalette:    cmds.TogglePalette,
			ToggleSidebar:    cmds.ToggleSidebar,
			ToggleRightPanel: cmds.ToggleRightPanel,
			ToggleTheme:      cmds.ToggleTheme,
			OpenSettings:     cmds.OpenSettings,
			OpenDiag:         cmds.OpenDiag,
			Edit:             cmds.Edit,
			CloseWindow:      func() { win.Close() },
			Quit:             func() { chrome.Save(); a.Quit() },
			About:            func() { m.ShowAbout(version) },
			OpenDocs:         func() { _ = vapp.OpenURL(docsURL) },
			InstallCLI:       cmds.InstallCLI,
			UninstallCLI:     cmds.UninstallCLI,
		})

		// A second launch (or a Dock click) brings this window back in front.
		waker.Bind(func() { chrome.BringForward() })
		return nil
	})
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
