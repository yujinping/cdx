package platform

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

// shellEnvTimeout bounds the login shell capture so a slow rc file cannot hold
// up the daemon start.
const shellEnvTimeout = 5 * time.Second

// loginShell is the shell a terminal would open for the user: $SHELL, or
// /bin/zsh when the app was launched without one.
func loginShell(getenv func(string) string) string {
	if getenv != nil {
		if s := strings.TrimSpace(getenv("SHELL")); s != "" {
			return s
		}
	}
	return "/bin/zsh"
}

// parseEnvNUL reads `env -0` output: NUL-separated KEY=VALUE records. Anything
// that is not such a record — a greeting or rc-file noise glued to the first
// record — is dropped.
func parseEnvNUL(data []byte) []string {
	out := make([]string, 0, bytes.Count(data, []byte{0}))
	for _, rec := range bytes.Split(data, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		if _, ok := envKey(string(rec)); ok {
			out = append(out, string(rec))
		}
	}
	return out
}

// envKey splits KEY=VALUE and checks KEY is a plain shell identifier.
func envKey(kv string) (string, bool) {
	i := strings.IndexByte(kv, '=')
	if i <= 0 {
		return "", false
	}
	key := kv[:i]
	for j := 0; j < len(key); j++ {
		c := key[j]
		switch {
		case c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9' && j > 0:
		default:
			return "", false
		}
	}
	return key, true
}

// mergeEnv layers over on base: an over entry replaces the base entry of the
// same key and joins the result when the key is new; base-only entries stay.
func mergeEnv(base, over []string) []string {
	if len(over) == 0 {
		return base
	}
	overKeys := make(map[string]bool, len(over))
	for _, kv := range over {
		if k, ok := envKey(kv); ok {
			overKeys[k] = true
		}
	}
	out := make([]string, 0, len(base)+len(over))
	for _, kv := range base {
		if k, ok := envKey(kv); ok && overKeys[k] {
			continue
		}
		out = append(out, kv)
	}
	seen := make(map[string]bool, len(over))
	for _, kv := range over {
		k, ok := envKey(kv)
		if !ok || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, kv)
	}
	return out
}

// shellEnvCommand runs the shell and returns its stdout; tests replace it.
type shellEnvCommand func(ctx context.Context, shell string, args, env []string) ([]byte, error)

// captureShellEnv reads the login shell's environment. Any failure, timeout or
// empty result returns nil so the caller keeps the app's own environment.
func captureShellEnv(shell string, env []string, timeout time.Duration, run shellEnvCommand) []string {
	if timeout <= 0 {
		timeout = shellEnvTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := run(ctx, shell, []string{"-l", "-i", "-c", "env -0"}, env)
	if err != nil || ctx.Err() != nil {
		return nil
	}
	captured := parseEnvNUL(out)
	if len(captured) == 0 {
		return nil
	}
	return captured
}

// runShellEnv executes the shell with stdin on /dev/null (a nil Stdin) so an
// interactive rc file cannot read from the terminal or block on input.
func runShellEnv(ctx context.Context, shell string, args, env []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, shell, args...)
	cmd.Env = env
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return stdout.Bytes(), nil
}

// ShellEnv collects the user's login shell environment — the exports a terminal
// has in ~/.zprofile, ~/.zshrc and friends — which a Finder/Dock launch never
// sees.
func ShellEnv() []string {
	return captureShellEnv(loginShell(os.Getenv), os.Environ(), shellEnvTimeout, runShellEnv)
}
