package main

import (
	"os"
	"strings"
	"testing"
)

// 这些是打包脚本与 GitHub Actions workflow 的契约测试：dmg 流水线跨 shell /
// workflow 多个文件，改名或漏掉某个环节（比如忘了把 dmg 加进 release 附件）
// 只有发版时才会发现，这里提前拦住。

func readPackagingFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读 %s 失败: %v", path, err)
	}
	return string(b)
}

func requireContains(t *testing.T, name, src string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(src, w) {
			t.Errorf("%s 缺少 %q", name, w)
		}
	}
}

func TestBuildAppShSupportsUniversalAndBundledCDX(t *testing.T) {
	s := readPackagingFile(t, "build-app.sh")
	requireContains(t, "build-app.sh", s,
		"ARCHS",              // 可指定多架构
		"lipo -create",       // 合并 universal
		"go tool viva build", // 页面主程序由 Viva 构建
		"--target darwin",    // 目标平台
		"--arch",             // 逐架构构建后 lipo
		"GOOS=darwin",        // 内嵌 cdx 交叉编译 darwin
		"BUNDLE_CDX",         // 可选内嵌 cdx
		"Contents/MacOS/cdx", // 内嵌到 app 同目录，findCDX 优先命中
		"./cmd/cdx",          // 内嵌的是 CLI 主包，不是根包
		"vtool",              // minos 降到 12.0 的既有步骤仍走
		"AppIcon.icns",       // 图标
		"CFBundleIdentifier", // Info.plist 契约
		"top.yujinping.cdx",
		"plutil -lint", // 自检
		"codesign --verify",
	)
}

func TestPackageDMGScript(t *testing.T) {
	path := "package-dmg.sh"
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("缺少 %s: %v", path, err)
	}
	if st.Mode()&0o111 == 0 {
		t.Fatalf("%s 没有可执行权限", path)
	}
	s := readPackagingFile(t, path)
	requireContains(t, path, s,
		"set -euo pipefail",
		"VERSION",
		`ARCHS="amd64 arm64"`,
		"BUNDLE_CDX=1",
		"hdiutil create",
		"Applications",
		"cdx-desktop.dmg",
		"cdx-desktop.app",
	)
}

func TestDesktopWorkflowBuildsDMGOnPush(t *testing.T) {
	s := readPackagingFile(t, "../.github/workflows/desktop.yml")
	requireContains(t, ".github/workflows/desktop.yml", s,
		"push:",
		"branches:",
		"master",
		`tags:`,
		"pull_request:",
		"workflow_dispatch:",
		"runs-on: macos-",
		"go-version-file: desktop/go.mod",
		"go tool viva vet",
		"package-dmg.sh",
		"upload-artifact@v4",
		"cdx-desktop.dmg",
	)
}

func TestReleaseWorkflowPublishesDMG(t *testing.T) {
	s := readPackagingFile(t, "../.github/workflows/release.yml")
	requireContains(t, ".github/workflows/release.yml", s,
		"desktop:",
		"runs-on: macos-",
		"package-dmg.sh",
		"cdx-desktop.dmg",
	)
	// publish 的校验和与 gh release 附件都要带上 dmg。
	if n := strings.Count(s, "dist/cdx-desktop.dmg"); n < 2 {
		t.Errorf("release.yml 中 dist/cdx-desktop.dmg 出现 %d 次，至少要出现在 SHA256SUMS 与 gh release 文件列表各一次", n)
	}
	// publish 必须等 desktop job 完成。
	if !strings.Contains(s, "      - desktop") {
		t.Errorf("release.yml 的 publish.needs 没有包含 desktop")
	}
}

func TestTestWorkflowRunsDesktopModule(t *testing.T) {
	s := readPackagingFile(t, "../.github/workflows/test.yml")
	requireContains(t, ".github/workflows/test.yml", s,
		"desktop:",
		"runs-on: macos-",
		"go-version-file: desktop/go.mod",
		"working-directory: desktop",
		"go vet ./...",
		"go test ./...",
	)
}
