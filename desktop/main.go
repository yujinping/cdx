// Command cdx-app opens the CDX web UI in a native macOS window (mygo /
// WKWebView), ensuring the cdx service is running first.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"sync/atomic"

	"github.com/egoist/mygo"
)

var version = "dev"

type cliAction int

const (
	actRun cliAction = iota
	actVersion
	actHelp
)

const usageText = `用法:
  cdx-app            启动 CDX 桌面窗口（自动确保 cdx 服务在跑）
  cdx-app --version  打印版本
  cdx-app --help     打印本用法

环境变量:
  CDX_BIN         指定 cdx 可执行文件路径（默认依次：同目录 cdx → PATH）
  CDX_STATE_DIR   状态目录（同 cdx，默认 ~/.codex-web）
`

func parseArgs(args []string) (cliAction, error) {
	fs := flag.NewFlagSet("cdx-app", flag.ContinueOnError)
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
	if runtime.GOOS != "darwin" {
		fmt.Fprintln(os.Stderr, "cdx-app 仅支持 macOS")
		os.Exit(2)
	}

	action, err := parseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "cdx-app: %v\n\n%s", err, usageText)
		os.Exit(2)
	}
	switch action {
	case actVersion:
		fmt.Println("cdx-app " + version)
		return
	case actHelp:
		fmt.Print(usageText)
		return
	}

	mygo.App.SetName("CDX")
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	var win atomic.Pointer[mygo.Window]
	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		if w := win.Load(); w != nil {
			w.Show()
			w.Restore()
			w.Focus()
		}
	})

	var fatal atomic.Bool
	mygo.App.WhenReady(func() {
		go func() {
			url, err := run(defaultDeps())
			if err != nil {
				fatal.Store(true)
				fmt.Fprintln(os.Stderr, "cdx-app: "+err.Error())
				w := mygo.NewWindow(mygo.WindowOptions{
					Title:     "CDX — 启动失败",
					Width:     720,
					Height:    420,
					MinWidth:  480,
					MinHeight: 320,
				})
				w.Page().LoadHTML(errPageHTML(err), "")
				return
			}
			w := mygo.NewWindow(mygo.WindowOptions{
				Title:     "CDX",
				URL:       url,
				Width:     1400,
				Height:    900,
				MinWidth:  640,
				MinHeight: 480,
				StateKey:  "main",
			})
			win.Store(w)
		}()
	})

	if err := mygo.App.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "cdx-app: "+err.Error())
		os.Exit(1)
	}
	if fatal.Load() {
		os.Exit(1)
	}
}
