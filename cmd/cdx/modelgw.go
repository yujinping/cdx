package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/yujinping/cdx/internal/kernel"
	"github.com/yujinping/cdx/internal/modelgw/configured"
	"github.com/yujinping/cdx/internal/modelgw/workbuddy"
)

const modelgwUsage = `cdx modelgw — 管理 cdx 模型网关的账号

用法:
  cdx modelgw login <instance> [--no-open]   发起 WorkBuddy 设备码登录并保存凭据
  cdx modelgw logout <instance>              删除该实例保存的凭据
  cdx modelgw status                         列出实例与凭据状态
`

func modelgwCommand(args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, modelgwUsage)
		return errors.New("缺少子命令")
	}
	switch args[0] {
	case "login":
		return modelgwLogin(args[1:])
	case "logout":
		return modelgwLogout(args[1:])
	case "status":
		return modelgwStatus()
	case "help", "-h", "--help":
		fmt.Print(modelgwUsage)
		return nil
	default:
		fmt.Fprint(os.Stderr, modelgwUsage)
		return fmt.Errorf("未知子命令 %q", args[0])
	}
}

// gatewayConfigLocation resolves the model gateway config file, migrating any
// legacy copy first so the CLI and the daemon read the same file.
func gatewayConfigLocation() (string, string) {
	dir := configDir()
	legacy, _ := kernel.MigrateConfigFiles(statePaths().dir, dir)
	if old := legacy[kernel.GatewayConfigFileName]; old != "" {
		return dir, old
	}
	return dir, filepath.Join(dir, kernel.GatewayConfigFileName)
}

func findModelgwInstance(instances []configured.Instance, id string) (configured.Instance, bool) {
	for _, instance := range instances {
		if string(instance.ID) == id {
			return instance, true
		}
	}
	return configured.Instance{}, false
}

func modelgwLogin(args []string) error {
	id := ""
	noOpen := false
	for _, arg := range args {
		if arg == "--no-open" {
			noOpen = true
			continue
		}
		if strings.HasPrefix(arg, "-") {
			return fmt.Errorf("未知参数 %q", arg)
		}
		if id == "" {
			id = arg
		}
	}
	if id == "" {
		return errors.New("用法: cdx modelgw login <instance> [--no-open]")
	}
	cfgDir, cfgPath := gatewayConfigLocation()
	instances, err := configured.LoadInstances(cfgPath)
	if err != nil {
		return err
	}
	instance, ok := findModelgwInstance(instances, id)
	if !ok {
		return fmt.Errorf("找不到模型网关实例 %q", id)
	}
	if !strings.EqualFold(instance.Adapter, "workbuddy") {
		return fmt.Errorf("实例 %q 的 adapter %q 不支持登录", id, instance.Adapter)
	}
	credentialPath := configured.ResolveCredentialPath(statePaths().dir, cfgDir, instance.ID, instance.Adapter, instance.CredentialFile)
	if credentialPath == "" {
		return errors.New("无法确定凭据文件位置")
	}
	realm := workbuddy.Realm(strings.ToLower(strings.TrimSpace(instance.Realm)))
	if realm == "" {
		realm = workbuddy.RealmCN
	}
	account, err := workbuddy.NewFileAccount(workbuddy.FileAccountConfig{
		Path: credentialPath, Realm: realm, BaseURL: instance.BaseURL,
	})
	if err != nil {
		return errors.New("WorkBuddy 凭据不可用")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	start, err := account.StartLogin(ctx)
	if err != nil {
		return errors.New("无法发起 WorkBuddy 登录，请检查网络后重试")
	}
	fmt.Printf("请在浏览器中打开以下地址完成 WorkBuddy 授权：\n%s\n", start.AuthURL)
	if !noOpen {
		openAuthURL(start.AuthURL)
	}
	deadline := start.ExpiresAt
	if deadline.IsZero() {
		deadline = time.Now().Add(10 * time.Minute)
	}
	for {
		done, err := account.PollLogin(ctx, start.State)
		if err != nil {
			if ctx.Err() != nil {
				return errors.New("已取消登录")
			}
			return errors.New("WorkBuddy 登录失败，请稍后重试")
		}
		if done {
			fmt.Printf("已登录 WorkBuddy，凭据保存在 %s\n", credentialPath)
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("登录超时，请重新执行 cdx modelgw login")
		}
		select {
		case <-ctx.Done():
			return errors.New("已取消登录")
		case <-time.After(2 * time.Second):
		}
	}
}

func modelgwLogout(args []string) error {
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		return errors.New("用法: cdx modelgw logout <instance>")
	}
	cfgDir, cfgPath := gatewayConfigLocation()
	instances, err := configured.LoadInstances(cfgPath)
	if err != nil {
		return err
	}
	instance, ok := findModelgwInstance(instances, args[0])
	if !ok {
		return fmt.Errorf("找不到模型网关实例 %q", args[0])
	}
	credentialPath := configured.ResolveCredentialPath(statePaths().dir, cfgDir, instance.ID, instance.Adapter, instance.CredentialFile)
	if credentialPath == "" {
		return errors.New("该实例没有凭据文件")
	}
	if err := os.Remove(credentialPath); err != nil && !os.IsNotExist(err) {
		return errors.New("无法删除凭据文件")
	}
	fmt.Printf("已退出 %s，凭据文件已删除\n", instance.ID)
	return nil
}

func modelgwStatus() error {
	cfgDir, cfgPath := gatewayConfigLocation()
	instances, err := configured.LoadInstances(cfgPath)
	if err != nil {
		return err
	}
	if len(instances) == 0 {
		fmt.Println("没有配置模型网关实例")
		return nil
	}
	for _, instance := range instances {
		credentialPath := configured.ResolveCredentialPath(statePaths().dir, cfgDir, instance.ID, instance.Adapter, instance.CredentialFile)
		state := "未登录"
		if credentialPath != "" {
			if _, err := os.Stat(credentialPath); err == nil {
				state = "已登录"
			}
		}
		name := strings.TrimSpace(instance.DisplayName)
		if name == "" {
			name = string(instance.ID)
		}
		fmt.Printf("%s\t%s\t%s\t%s\n", instance.ID, instance.Adapter, name, state)
	}
	return nil
}

// openAuthURL opens the WorkBuddy authorization page in the system browser.
func openAuthURL(url string) {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.Command("open", url)
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		command = exec.Command("xdg-open", url)
	}
	_ = command.Start()
}
