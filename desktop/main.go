// Command cdx-desktop is the native CDX desktop application built with Viva.
// It ensures the cdx daemon is running and then drives the whole UI over the
// daemon's HTTP + SSE protocol (see desktop/cdxclient).
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"github.com/yujinping/cdx/desktop/platform"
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

// model is the placeholder page used until the real UI model lands
// (desktop/ui). It reports connection status and startup errors.
type model struct {
	status  string
	errText string
}

func (m *model) page() {
	ui.Column().Fill().Pad(24).Gap(12).Children(func() {
		ui.Text("CDX").FontSize(20).Bold()
		if m.errText != "" {
			ui.Text(m.errText)
			return
		}
		ui.Text(m.status)
	})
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

	m := &model{status: "正在连接 CDX 服务…"}
	deps := platform.DefaultDeps()
	if ep, ok := platform.FromEnv(deps.Getenv); ok {
		m.status = "已连接 " + ep.Base
	} else if ep, err := platform.Run(deps); err != nil {
		m.errText = "CDX 启动失败: " + err.Error()
	} else {
		m.status = "已连接 " + ep.Base
	}

	if err := desktop.Run(app.Config{
		Title:     "CDX",
		Width:     1200,
		Height:    800,
		MinWidth:  640,
		MinHeight: 480,
	}, ui.PageConfig{View: m.page}); err != nil {
		fmt.Fprintln(os.Stderr, "cdx-desktop: "+err.Error())
		os.Exit(1)
	}
}
