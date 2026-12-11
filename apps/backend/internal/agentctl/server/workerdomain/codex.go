package workerdomain

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

//go:embed codex_requirements.toml
var requirements string

var ErrProfile = errors.New("protected launch requires the qualified Linux Codex ACP installation")

type CodexProfile struct {
	Command                             []string
	Checkout, CredentialHome, ReportURL string
}

type codexLaunch struct {
	Launch
	private string
}

func (l *codexLaunch) Release(ctx context.Context) error {
	if err := l.Launch.Release(ctx); err != nil {
		return err
	}
	return os.RemoveAll(l.private)
}

// PrepareCodex accepts only the native writer set qualified with this command
// and installs its managed configuration outside the shared checkout.
func PrepareCodex(ctx context.Context, p CodexProfile) (Launch, error) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || len(p.Command) != 1 {
		return nil, ErrProfile
	}
	bundle, err := qualifiedBundle(p.Command[0])
	if err != nil {
		return nil, err
	}
	checkout, err := filepath.EvalSymlinks(p.Checkout)
	if err != nil || !filepath.IsAbs(checkout) || checkout == "/" || checkout != filepath.Clean(p.Checkout) {
		return nil, ErrProfile
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return nil, ErrProfile
	}
	node, err = filepath.EvalSymlinks(node)
	if err != nil {
		return nil, err
	}
	private, err := os.MkdirTemp("", "kandev-protected-codex-")
	if err != nil {
		return nil, err
	}
	argv, err := p.sandbox(private, bundle, checkout, node)
	if err == nil {
		var owner Launch
		owner, err = Prepare(ctx, argv)
		if err == nil {
			return &codexLaunch{owner, private}, nil
		}
	}
	return nil, errors.Join(err, os.RemoveAll(private))
}

func qualifiedBundle(binary string) (string, error) {
	if !filepath.IsAbs(binary) {
		return "", ErrProfile
	}
	index, err := filepath.EvalSymlinks(binary)
	if err != nil {
		return "", ErrProfile
	}
	suffix := "/node_modules/@agentclientprotocol/codex-acp/dist/index.js"
	root, ok := strings.CutSuffix(index, suffix)
	if !ok || root == "" {
		return "", ErrProfile
	}
	packages := map[string]string{"@agentclientprotocol/codex-acp": "2.12.1", "@openai/codex-linux-x64": "0.172.0-linux-x64"}
	for pkg, want := range packages {
		data, err := os.ReadFile(filepath.Join(root, "node_modules", pkg, "package.json"))
		var manifest struct{ Version string }
		if err != nil || json.Unmarshal(data, &manifest) != nil || manifest.Version != want {
			return "", ErrProfile
		}
	}
	return root, nil
}

func (p CodexProfile) sandbox(private, bundle, checkout, node string) ([]string, error) {
	auth, err := filepath.EvalSymlinks(filepath.Join(p.CredentialHome, "auth.json"))
	if err != nil {
		return nil, fmt.Errorf("%w: provider login unavailable", ErrProfile)
	}
	if !safeCheckoutMount(checkout, auth, node, private, bundle) {
		return nil, ErrProfile
	}
	home, policy := filepath.Join(private, "home"), filepath.Join(private, "policy")
	for _, dir := range []string{home, policy} {
		if err = os.Mkdir(dir, 0700); err != nil {
			return nil, err
		}
	}
	body := requirements
	if p.ReportURL != "" {
		body = strings.Replace(body, "[mcp_servers]", "[mcp_servers.errand_report.identity]\nurl = "+strconv.Quote(p.ReportURL), 1)
	}
	if err = os.WriteFile(filepath.Join(policy, "requirements.toml"), []byte(body), 0600); err != nil {
		return nil, err
	}
	bwrap := filepath.Join(bundle, "node_modules/@openai/codex-linux-x64/vendor/x86_64-unknown-linux-musl/codex-resources/bwrap")
	bw := []string{bwrap, "--die-with-parent", "--unshare-pid", "--unshare-ipc", "--clearenv", "--ro-bind", "/usr", "/usr", "--symlink", "usr/bin", "/bin", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp"}
	for _, name := range []string{"passwd", "group", "hosts", "nsswitch.conf", "resolv.conf", "ssl", "ca-certificates", "localtime", "ld.so.cache", "os-release"} {
		path := filepath.Join("/etc", name)
		if _, err := os.Stat(path); err == nil {
			bw = append(bw, "--ro-bind", path, path)
		}
	}
	return append(bw, "--ro-bind", bundle, "/opt/bridge", "--ro-bind", node, "/opt/node/bin/node", "--ro-bind", policy, "/etc/codex", "--bind", checkout, checkout, "--bind", home, "/home/worker", "--ro-bind", auth, "/home/worker/auth.json", "--setenv", "PATH", "/opt/node/bin:/usr/bin:/bin", "--setenv", "HOME", "/home/worker", "--setenv", "CODEX_HOME", "/home/worker", "--setenv", "CODEX_CONFIG", `{"model":"gpt-6.1-sol","web_search":"disabled","sandbox_mode":"workspace-write"}`, "--chdir", checkout, "--", "/opt/node/bin/node", "/opt/bridge/node_modules/@agentclientprotocol/codex-acp/dist/index.js"), nil
}

func CheckCommand(binary string) error {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return ErrProfile
	}
	_, err := qualifiedBundle(binary)
	return err
}

func InstalledCommand() (string, error) {
	p, err := exec.LookPath("codex-acp")
	if err != nil {
		return "", ErrProfile
	}
	if err = CheckCommand(p); err != nil {
		return "", err
	}
	return p, nil
}

// QualifyHost checks the installed profile and asks the user manager to
// apply the protected service settings before any provider is allocated.
func QualifyHost(ctx context.Context) (string, error) {
	cmd, err := InstalledCommand()
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "kandev-writer-preflight-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	credentials := os.Getenv("CODEX_HOME")
	if credentials == "" {
		credentials = filepath.Join(home, ".codex")
	}
	p := CodexProfile{Command: []string{cmd}, Checkout: dir, CredentialHome: credentials}
	l, err := PrepareCodex(ctx, p)
	if err != nil {
		return "", err
	}
	// The check reserves a real retained cgroup object and builds the exact
	// sandbox. Only the eventual allocation can attest live service placement.
	if err = l.Release(ctx); err != nil {
		return "", err
	}
	return cmd, nil
}

// The checkout stays separate from host-side inputs and fixed sandbox mounts.
func safeCheckoutMount(checkout string, inputs ...string) bool {
	protected := []string{"/usr", "/bin", "/lib", "/lib64", "/etc", "/proc", "/dev", "/sys", "/run", "/opt/bridge", "/opt/node", "/home/worker"}
	for _, path := range append(protected, inputs...) {
		if checkout == path || strings.HasPrefix(path, checkout+"/") || strings.HasPrefix(checkout, path+"/") {
			return false
		}
	}
	return checkout != "/tmp"
}
