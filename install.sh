#!/usr/bin/env bash
# cdx 一键安装脚本
#
#   curl -fsSL https://raw.githubusercontent.com/yujinping/cdx/master/install.sh | bash
#
# 选项：
#   --version v0.6.1   安装指定版本（默认 latest）
#   --dir DIR          安装到 DIR（默认 /usr/local/bin 或 ~/.local/bin）
#   --prefix DIR       安装到 DIR/bin
#   --no-path          不修改 shell 配置里的 PATH
#   --help             显示帮助

set -euo pipefail

REPO="yujinping/cdx"
VERSION="latest"
INSTALL_DIR="${CDX_INSTALL_DIR:-}"
PREFIX="${CDX_PREFIX:-}"
ADD_PATH=1

usage() {
  cat <<'EOF'
用法：install.sh [选项]

  --version VERSION   安装指定版本，例如 v0.6.1（默认 latest）
  --dir DIR           安装目录（默认 /usr/local/bin；不可写时用 ~/.local/bin）
  --prefix DIR        安装到 DIR/bin
  --no-path           不自动把安装目录写进 shell 配置
  -h, --help          显示本帮助

环境变量：
  CDX_INSTALL_DIR     同 --dir
  CDX_PREFIX          同 --prefix
  CDX_VERSION         同 --version
EOF
}

die() {
  printf '错误：%s\n' "$*" >&2
  exit 1
}

need_cmd() {
  command -v "$1" >/dev/null 2>&1 || die "缺少命令：$1"
}

while [ $# -gt 0 ]; do
  case "$1" in
    --version)
      [ $# -ge 2 ] || die "--version 需要一个版本号"
      VERSION="$2"
      shift 2
      ;;
    --dir)
      [ $# -ge 2 ] || die "--dir 需要一个目录"
      INSTALL_DIR="$2"
      shift 2
      ;;
    --prefix)
      [ $# -ge 2 ] || die "--prefix 需要一个目录"
      PREFIX="$2"
      shift 2
      ;;
    --no-path)
      ADD_PATH=0
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      die "未知参数：$1（用 --help 查看用法）"
      ;;
  esac
done

need_cmd curl
need_cmd uname
need_cmd mktemp

raw_os=$(uname -s)
case "$raw_os" in
  Darwin) os="darwin" ;;
  Linux) os="linux" ;;
  *) die "只支持 macOS 和 Linux（当前：$raw_os）；Windows 请先装 WSL2" ;;
esac

raw_arch=$(uname -m)
case "$raw_arch" in
  x86_64|amd64) arch="amd64" ;;
  arm64|aarch64) arch="arm64" ;;
  *) die "不支持的 CPU 架构：$raw_arch" ;;
esac

if [ "$os" = "linux" ] && [ "$arch" = "arm64" ]; then
  die "暂未提供 linux-arm64 预编译包；可在源码目录执行 go build -o cdx ./cmd/cdx"
fi

asset="cdx-${os}-${arch}"

case "$VERSION" in
  latest|"") tag="latest" ;;
  v*) tag="$VERSION" ;;
  *) tag="v$VERSION" ;;
esac

if [ "$tag" = "latest" ]; then
  base="https://github.com/${REPO}/releases/latest/download"
else
  base="https://github.com/${REPO}/releases/download/${tag}"
fi

tmp=$(mktemp -d "${TMPDIR:-/tmp}/cdx-install.XXXXXX")
trap 'rm -rf "$tmp"' EXIT HUP INT TERM

printf '下载 %s/%s ...\n' "$base" "$asset"
curl -fL --retry 3 --connect-timeout 15 \
  -o "$tmp/$asset" "$base/$asset" \
  || die "下载失败；请检查网络，或到 https://github.com/${REPO}/releases 手动下载"

if curl -fsSL --retry 2 --connect-timeout 15 \
  -o "$tmp/SHA256SUMS" "$base/SHA256SUMS" 2>/dev/null; then
  expected=$(awk -v a="$asset" '
    {
      name = $2
      sub(/^\*/, "", name)
      if (name == a) { print $1; exit }
    }
  ' "$tmp/SHA256SUMS")
  [ -n "$expected" ] || die "SHA256SUMS 中没有找到 $asset"

  if command -v sha256sum >/dev/null 2>&1; then
    actual=$(sha256sum "$tmp/$asset" | awk '{print $1}')
  else
    need_cmd shasum
    actual=$(shasum -a 256 "$tmp/$asset" | awk '{print $1}')
  fi

  [ "$expected" = "$actual" ] || die "SHA256 校验失败（期望 $expected，实际 $actual）"
  printf 'SHA256 校验通过\n'
else
  printf '提示：未找到 SHA256SUMS，跳过校验\n'
fi

if [ -n "$INSTALL_DIR" ]; then
  dir="$INSTALL_DIR"
elif [ -n "$PREFIX" ]; then
  dir="${PREFIX%/}/bin"
elif [ -w "/usr/local/bin" ]; then
  dir="/usr/local/bin"
else
  dir="${HOME}/.local/bin"
fi

mkdir -p "$dir" || die "无法创建安装目录：$dir"
install -m 755 "$tmp/$asset" "$dir/cdx" || die "写入 $dir/cdx 失败（可能需要 sudo）"

case ":${PATH:-}:" in
  *":$dir:"*) in_path=1 ;;
  *) in_path=0 ;;
esac

if [ "$in_path" -eq 0 ]; then
  if [ "$ADD_PATH" -eq 1 ]; then
    shell_name=$(basename "${SHELL:-}")
    case "$shell_name" in
      zsh) rc="$HOME/.zshrc" ;;
      bash) rc="$HOME/.bashrc" ;;
      *) rc="" ;;
    esac
    if [ -n "$rc" ]; then
      touch "$rc"
      if ! grep -q 'added by cdx installer' "$rc" 2>/dev/null; then
        # shellcheck disable=SC2016
        printf '\n# added by cdx installer\nexport PATH="%s:$PATH"\n' "$dir" >> "$rc"
        printf '已把 %s 加入 PATH（%s），新终端生效\n' "$dir" "$rc"
      fi
    fi
  fi
  # shellcheck disable=SC2016
  printf '当前终端如仍找不到 cdx，先执行：\n  export PATH="%s:$PATH"\n\n' "$dir"
fi

if ! installed_version=$("$dir/cdx" version 2>/dev/null | head -n 1); then
  die "安装后自检失败：$dir/cdx 无法执行"
fi

printf '已安装到：%s\n' "$dir/cdx"
printf '%s\n\n' "$installed_version"
printf '接下来：\n  cdx start\n'