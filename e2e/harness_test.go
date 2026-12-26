//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
)

var (
	sharedBinary  string
	sharedBrowser playwright.Browser
)

func TestMain(m *testing.M) {
	os.Exit(runSuite(m))
}

// runSuite builds the binary once, starts Playwright and Chromium once, then
// lets every test drive its own doorward process against its own stubs.
func runSuite(m *testing.M) int {
	root, err := repoRoot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e: %v\n", err)
		return 1
	}
	tmp, err := os.MkdirTemp("", "doorward-e2e-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e: create temp dir: %v\n", err)
		return 1
	}
	defer os.RemoveAll(tmp)

	sharedBinary = filepath.Join(tmp, "doorward-e2e"+exeSuffix())
	build := exec.Command("go", "build", "-o", sharedBinary, ".")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: go build: %v\n%s\n", err, out)
		return 1
	}

	pw, err := playwright.Run()
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"e2e: start Playwright: %v\n\n"+
				"The Playwright driver or Chromium is not installed. Run one of:\n"+
				"  pwsh -File scripts/e2e.ps1\n"+
				"  bash scripts/e2e.sh\n", err)
		return 1
	}
	defer func() { _ = pw.Stop() }()

	browser, err := pw.Chromium.Launch(playwright.BrowserTypeLaunchOptions{
		Headless: playwright.Bool(true),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"e2e: launch Chromium: %v\n\n"+
				"Install the browser with one of:\n"+
				"  pwsh -File scripts/e2e.ps1\n"+
				"  bash scripts/e2e.sh\n", err)
		return 1
	}
	defer func() { _ = browser.Close() }()
	sharedBrowser = browser

	return m.Run()
}

func repoRoot() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("locate harness source file")
	}
	return filepath.Dir(filepath.Dir(file)), nil
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// doorward is one running instance of the binary under test.
type doorward struct {
	base string
}

// seedService mirrors the JSON shape services.json stores. The harness normally
// writes the deployment's three services before each start, so the routes under
// test are the data-driven ones a live install would load; a test that needs a
// different list passes its own seed, and the empty-state test uses [].
type seedService struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	Icon        string `json:"icon"`
	Description string `json:"description,omitempty"`
	Cover       string `json:"cover,omitempty"`
	Accent      string `json:"accent,omitempty"`
	Category    string `json:"category,omitempty"`
	Favorite    bool   `json:"favorite,omitempty"`

	StartCommand string `json:"startCommand,omitempty"`
	StopCommand  string `json:"stopCommand,omitempty"`
	WorkDir      string `json:"workDir,omitempty"`

	Proxy    string `json:"proxy,omitempty"`
	Target   string `json:"target,omitempty"`
	Redirect bool   `json:"redirect,omitempty"`
}

// deploymentSeed is the service list a live install would load: the three
// deployment tiles, with the in-process stubs as proxy targets.
func deploymentSeed(fb, ascii *stub) []seedService {
	return []seedService{
		{Name: "Router Admin", URL: "http://10.28.95.1", Icon: "fa-solid fa-wifi"},
		{
			Name:   "File Browser",
			URL:    "/filebrowser",
			Icon:   "fa-solid fa-folder",
			Proxy:  "/filebrowser",
			Target: fb.URL(),
		},
		{
			Name:     "ASCII Studio",
			URL:      "/ascii/",
			Icon:     "fa-solid fa-font",
			Proxy:    "/ascii",
			Target:   ascii.URL(),
			Redirect: true,
		},
	}
}

// writeServicesSeed persists seed next to the binary. Each start helper calls
// it, so one test's edits never leak into the next test. A non-nil empty slice
// writes "[]", which the server treats as a valid empty dashboard; nil would
// write "null" and hide the intent, so reject it here.
func writeServicesSeed(t *testing.T, seed []seedService) {
	t.Helper()

	if seed == nil {
		t.Fatal("services seed must be non-nil; use []seedService{} for an empty dashboard")
	}

	data, err := json.MarshalIndent(seed, "", "  ")
	if err != nil {
		t.Fatalf("encode services seed: %v", err)
	}
	data = append(data, '\n')

	path := servicesFile(t)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// startDoorward starts the binary with the three deployment services.
func startDoorward(t *testing.T, fb, ascii *stub) *doorward {
	t.Helper()
	return startDoorwardWithSeed(t, deploymentSeed(fb, ascii))
}

// startDoorwardWithSeed starts the binary with seed as its persisted list.
func startDoorwardWithSeed(t *testing.T, seed []seedService) *doorward {
	t.Helper()

	port := freePort(t)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	writeServicesSeed(t, seed)

	// Loopback-only avoids Windows Firewall prompts and keeps the suite
	// hermetic; the tests only need localhost.
	cmd := exec.Command(sharedBinary, "-host", "127.0.0.1")
	cmd.Env = append(os.Environ(), "PORT="+strconv.Itoa(port))
	out := &syncBuffer{}
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Start(); err != nil {
		t.Fatalf("start doorward: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		killProcessTree(cmd.Process)
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Errorf("doorward (pid %d) did not exit after kill", cmd.Process.Pid)
		}
		if t.Failed() {
			t.Logf("doorward output:\n%s", out.String())
		}
	})

	waitReady(t, base, done, out)
	return &doorward{base: base}
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve a free port: %v", err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

// waitReady polls GET / until the dashboard answers or the process dies.
func waitReady(t *testing.T, base string, done <-chan error, out *syncBuffer) {
	t.Helper()
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			t.Fatalf("doorward exited before serving %s: %v\n%s", base, err, out.String())
		default:
		}
		resp, err := client.Get(base + "/")
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("doorward did not answer %s/ within 10s\n%s", base, out.String())
}

// killProcessTree makes sure no listener survives the test. On Windows the
// binary is killed with its whole tree; elsewhere a normal kill is enough.
func killProcessTree(proc *os.Process) {
	if proc == nil {
		return
	}
	if runtime.GOOS == "windows" {
		_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(proc.Pid)).Run()
		return
	}
	_ = proc.Kill()
}

// newPage gives each test a fresh browser context and page.
func newPage(t *testing.T, base string) playwright.Page {
	t.Helper()
	ctx, err := sharedBrowser.NewContext(playwright.BrowserNewContextOptions{
		BaseURL: playwright.String(base),
	})
	if err != nil {
		t.Fatalf("new browser context: %v", err)
	}
	t.Cleanup(func() { _ = ctx.Close() })

	page, err := ctx.NewPage()
	if err != nil {
		t.Fatalf("new page: %v", err)
	}

	// The dashboard must be self-contained, so every request leaves the test
	// origin only for an aborted route: no test depends on (or waits for)
	// internet access. Data URLs are local and allowed.
	if err := page.Route("**/*", func(route playwright.Route) {
		u := route.Request().URL()
		if u == base || strings.HasPrefix(u, base+"/") || strings.HasPrefix(u, "data:") {
			_ = route.Continue()
			return
		}
		_ = route.Abort()
	}); err != nil {
		t.Fatalf("route same-origin requests: %v", err)
	}
	return page
}
