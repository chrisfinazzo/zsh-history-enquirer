package e2e_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zthxxx/zshireki/e2e/harness"
)

// Fake release catalogue served to install.sh. The newest entry is a draft
// (must be skipped), followed by a prerelease newer than the latest stable.
const (
	s09Repo         = "zthxxx/zshireki"
	s09Draft        = "9.3.0"
	s09Beta         = "9.2.0-beta.1"
	s09Stable       = "9.1.0"
	s09OlderStable  = "9.0.0"
	s09SystemPATH   = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	s09MinimalPATH  = "/usr/sbin:/usr/bin:/sbin:/bin"
	s09MarkerStart  = "# >>> zshireki >>>"
	s09InstallerTTL = 90 * time.Second
)

type s09LatestMode int

const (
	// s09LatestOK serves the stable release from the /releases/latest API.
	s09LatestOK s09LatestMode = iota
	// s09LatestAPIError fails every API call (rate limit) so install.sh must use
	// the HTML redirect for stable and the releases Atom feed for beta.
	s09LatestAPIError
	// s09LatestNone mimics a repository with prereleases only (API 404, redirect without tag).
	s09LatestNone
)

type s09Release struct {
	URL        string `json:"url"`
	TagName    string `json:"tag_name"`
	Name       string `json:"name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Body       string `json:"body"`
}

// fakeReleaseServer emulates the GitHub API and release download endpoints that
// install.sh consumes, with archives built from the binary and plugin under test.
type fakeReleaseServer struct {
	*httptest.Server
	t           *testing.T
	goos        string
	goarch      string
	archives    map[string][]byte
	mu          sync.Mutex
	latestMode  s09LatestMode
	corrupt     map[string]bool
	requestLogs []string
}

func newFakeReleaseServer(t *testing.T) *fakeReleaseServer {
	t.Helper()
	cfg := harness.LoadEnvConfig()
	binary, err := os.ReadFile(cfg.BinaryPath)
	if err != nil {
		t.Fatalf("read E2E binary %s: %v", cfg.BinaryPath, err)
	}
	plugin, err := os.ReadFile(cfg.PluginPath)
	if err != nil {
		t.Fatalf("read E2E plugin %s: %v", cfg.PluginPath, err)
	}

	f := &fakeReleaseServer{
		t:        t,
		goos:     runtime.GOOS,
		goarch:   runtime.GOARCH,
		archives: map[string][]byte{},
		corrupt:  map[string]bool{},
	}
	for _, v := range []string{s09Draft, s09Beta, s09Stable, s09OlderStable} {
		f.archives[v] = buildReleaseArchive(t, binary, plugin, v)
	}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeReleaseServer) assetName(version string) string {
	return fmt.Sprintf("zshireki_%s_%s_%s.tar.gz", version, f.goos, f.goarch)
}

func (f *fakeReleaseServer) release(version string, draft, prerelease bool) s09Release {
	return s09Release{
		URL:        f.URL + "/api/repos/" + s09Repo + "/releases/" + version,
		TagName:    "v" + version,
		Name:       "v" + version,
		Draft:      draft,
		Prerelease: prerelease,
		// Escaped quotes and commas inside the body must not confuse the tag parser.
		Body: `notes, see "tag_name": "v0.0.1" and {braces}`,
	}
}

func (f *fakeReleaseServer) setLatestMode(m s09LatestMode) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.latestMode = m
}

func (f *fakeReleaseServer) setCorrupt(version string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.corrupt[version] = true
}

func (f *fakeReleaseServer) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requestLogs...)
}

func (f *fakeReleaseServer) downloadedVersions() []string {
	var versions []string
	for _, p := range f.requests() {
		for v := range f.archives {
			if strings.HasSuffix(p, "/"+f.assetName(v)) {
				versions = append(versions, v)
			}
		}
	}
	return versions
}

func (f *fakeReleaseServer) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requestLogs = append(f.requestLogs, r.URL.Path)
	mode := f.latestMode
	f.mu.Unlock()

	apiPrefix := "/api/repos/" + s09Repo + "/releases"
	webPrefix := "/gh/" + s09Repo + "/releases"
	switch {
	case r.URL.Path == apiPrefix+"/latest":
		switch mode {
		case s09LatestAPIError:
			http.Error(w, `{"message":"API rate limit exceeded"}`, http.StatusForbidden)
		case s09LatestNone:
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		default:
			f.writeJSON(w, f.release(s09Stable, false, false))
		}
	case r.URL.Path == apiPrefix && mode == s09LatestAPIError:
		http.Error(w, `{"message":"API rate limit exceeded"}`, http.StatusForbidden)
	case r.URL.Path == webPrefix+".atom":
		// The feed lists published releases newest first; drafts never appear in it.
		w.Header().Set("Content-Type", "application/atom+xml")
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><feed xmlns="http://www.w3.org/2005/Atom">`)
		for _, v := range []string{s09Beta, s09Stable, s09OlderStable} {
			fmt.Fprintf(&b, `<entry><id>tag:github.com,2008:Repository/1/v%s</id>`+
				`<link rel="alternate" type="text/html" href="%s%s/tag/v%s"/><title>v%s</title></entry>`,
				v, f.URL, webPrefix, v, v)
		}
		b.WriteString(`</feed>`)
		_, _ = w.Write([]byte(b.String()))
	case r.URL.Path == apiPrefix:
		f.writeJSON(w, []s09Release{
			f.release(s09Draft, true, false),
			f.release(s09Beta, false, true),
			f.release(s09Stable, false, false),
			f.release(s09OlderStable, false, false),
		})
	case r.URL.Path == webPrefix+"/latest":
		if mode == s09LatestNone {
			http.Redirect(w, r, webPrefix, http.StatusFound)
			return
		}
		http.Redirect(w, r, webPrefix+"/tag/v"+s09Stable, http.StatusFound)
	case r.URL.Path == webPrefix || strings.HasPrefix(r.URL.Path, webPrefix+"/tag/"):
		_, _ = w.Write([]byte("<html>release page</html>"))
	case strings.HasPrefix(r.URL.Path, webPrefix+"/download/v"):
		f.serveDownload(w, strings.TrimPrefix(r.URL.Path, webPrefix+"/download/v"))
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeReleaseServer) serveDownload(w http.ResponseWriter, rest string) {
	version, file, ok := strings.Cut(rest, "/")
	archive, known := f.archives[version]
	if !ok || !known {
		http.Error(w, "404 page not found", http.StatusNotFound)
		return
	}
	switch file {
	case f.assetName(version):
		_, _ = w.Write(archive)
	case "checksums.txt":
		sum := sha256.Sum256(archive)
		f.mu.Lock()
		if f.corrupt[version] {
			sum = sha256.Sum256(append([]byte("tampered"), archive...))
		}
		f.mu.Unlock()
		var b strings.Builder
		for _, other := range []string{"darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64"} {
			name := fmt.Sprintf("zshireki_%s_%s.tar.gz", version, other)
			if name == f.assetName(version) {
				fmt.Fprintf(&b, "%s  %s\n", hex.EncodeToString(sum[:]), name)
				continue
			}
			fmt.Fprintf(&b, "%064d  %s\n", 0, name)
		}
		_, _ = w.Write([]byte(b.String()))
	default:
		http.Error(w, "404 page not found", http.StatusNotFound)
	}
}

func (f *fakeReleaseServer) writeJSON(w http.ResponseWriter, v any) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		f.t.Errorf("marshal fake release JSON: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(data)
}

// buildReleaseArchive mirrors the GoReleaser archive layout: zshireki at the root
// plus plugin/zshireki.plugin.zsh; VERSION makes every version's digest unique.
func buildReleaseArchive(t *testing.T, binary, plugin []byte, version string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	modTime := time.Unix(1700000000, 0)
	entries := []struct {
		name string
		mode int64
		data []byte
		dir  bool
	}{
		{name: "zshireki", mode: 0o755, data: binary},
		{name: "plugin/", mode: 0o755, dir: true},
		{name: "plugin/zshireki.plugin.zsh", mode: 0o644, data: plugin},
		{name: "VERSION", mode: 0o644, data: []byte(version + "\n")},
	}
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: e.mode, ModTime: modTime, Typeflag: tar.TypeReg, Size: int64(len(e.data))}
		if e.dir {
			hdr.Typeflag = tar.TypeDir
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar header %s: %v", e.name, err)
		}
		if !e.dir {
			if _, err := tw.Write(e.data); err != nil {
				t.Fatalf("tar write %s: %v", e.name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return buf.Bytes()
}

type installerRun struct {
	output   string
	exitCode int
}

// runInstaller executes install.sh with POSIX `sh` (dash on Debian, busybox ash on
// Alpine) against the fake release server inside an isolated HOME.
func runInstaller(t *testing.T, srv *fakeReleaseServer, homeDir string, args ...string) installerRun {
	t.Helper()
	cfg := harness.LoadEnvConfig()
	cmdArgs := append([]string{cfg.InstallScript}, args...)
	ctx, cancel := context.WithTimeout(t.Context(), s09InstallerTTL)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", cmdArgs...)
	cmd.Dir = homeDir
	cmd.Env = []string{
		"HOME=" + homeDir,
		"ZDOTDIR=" + homeDir,
		"PATH=" + s09SystemPATH,
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
		"NO_COLOR=1",
		"TMPDIR=" + t.TempDir(),
		"ZSHIREKI_DOWNLOAD_BASE=" + srv.URL + "/gh/" + s09Repo + "/releases/download",
		"ZSHIREKI_API_BASE=" + srv.URL + "/api",
	}
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("install.sh %v timed out after %s\noutput:\n%s", args, s09InstallerTTL, out)
	}
	run := installerRun{output: string(out)}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		run.exitCode = exitErr.ExitCode()
	default:
		t.Fatalf("run install.sh %v: %v\noutput:\n%s", args, err, out)
	}
	return run
}

func requireInstallerExit(t *testing.T, run installerRun, want int) {
	t.Helper()
	if run.exitCode != want {
		t.Fatalf("install.sh exit code = %d, want %d\noutput:\n%s", run.exitCode, want, run.output)
	}
}

func requireDownloaded(t *testing.T, srv *fakeReleaseServer, want string) {
	t.Helper()
	got := srv.downloadedVersions()
	if len(got) != 1 || got[0] != want {
		t.Fatalf("downloaded versions = %v, want exactly [%s]\nrequests: %v", got, want, srv.requests())
	}
}

func requireInstalledFiles(t *testing.T, installDir string) {
	t.Helper()
	exe := filepath.Join(installDir, "bin", "zshireki")
	info, err := os.Stat(exe)
	if err != nil {
		t.Fatalf("installed binary missing: %v", err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("installed binary %s is not executable (mode %v)", exe, info.Mode())
	}
	if out, err := exec.CommandContext(t.Context(), exe, "--version").CombinedOutput(); err != nil {
		t.Fatalf("%s --version failed: %v\n%s", exe, err, out)
	}
	cfg := harness.LoadEnvConfig()
	wantPlugin, err := os.ReadFile(cfg.PluginPath)
	if err != nil {
		t.Fatalf("read E2E plugin: %v", err)
	}
	gotPlugin, err := os.ReadFile(filepath.Join(installDir, "plugin", "zshireki.plugin.zsh"))
	if err != nil {
		t.Fatalf("installed plugin missing: %v", err)
	}
	if !bytes.Equal(gotPlugin, wantPlugin) {
		t.Fatalf("installed plugin differs from release plugin")
	}
	entries, err := os.ReadDir(filepath.Join(installDir, "bin"))
	if err != nil {
		t.Fatalf("read bin dir: %v", err)
	}
	for _, e := range entries {
		if e.Name() != "zshireki" {
			t.Fatalf("unexpected leftover file in bin dir: %s", e.Name())
		}
	}
}

func writeSentinelZshrc(t *testing.T, homeDir string) []byte {
	t.Helper()
	content := []byte(s08BaseZshrc(homeDir))
	if err := os.WriteFile(filepath.Join(homeDir, ".zshrc"), content, 0o644); err != nil {
		t.Fatalf("write .zshrc: %v", err)
	}
	return content
}

func requireZshrcUnchanged(t *testing.T, homeDir string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(homeDir, ".zshrc"))
	if err != nil {
		t.Fatalf("read .zshrc: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf(".zshrc was modified:\n--- want\n%s\n--- got\n%s", want, got)
	}
}

func TestS09_InstallerStableChannelNoSetup(t *testing.T) {
	srv := newFakeReleaseServer(t)
	homeDir := t.TempDir()
	rc := writeSentinelZshrc(t, homeDir)

	run := runInstaller(t, srv, homeDir, "--no-setup")
	requireInstallerExit(t, run, 0)
	requireDownloaded(t, srv, s09Stable)
	requireInstalledFiles(t, filepath.Join(homeDir, ".zshireki"))
	requireZshrcUnchanged(t, homeDir, rc)
	if !strings.Contains(run.output, "zshireki v"+s09Stable) {
		t.Fatalf("installer output does not mention v%s:\n%s", s09Stable, run.output)
	}
}

func TestS09_InstallerStableFallsBackToLatestRedirect(t *testing.T) {
	srv := newFakeReleaseServer(t)
	srv.setLatestMode(s09LatestAPIError)
	homeDir := t.TempDir()

	run := runInstaller(t, srv, homeDir, "--no-setup", "--install-dir", filepath.Join(homeDir, "custom-root"))
	requireInstallerExit(t, run, 0)
	requireDownloaded(t, srv, s09Stable)
	requireInstalledFiles(t, filepath.Join(homeDir, "custom-root"))
}

func TestS09_InstallerStableWithoutStableReleaseSuggestsBeta(t *testing.T) {
	srv := newFakeReleaseServer(t)
	srv.setLatestMode(s09LatestNone)
	homeDir := t.TempDir()

	run := runInstaller(t, srv, homeDir, "--no-setup")
	requireInstallerExit(t, run, 1)
	if !strings.Contains(run.output, "--channel beta") {
		t.Fatalf("missing --channel beta suggestion:\n%s", run.output)
	}
	if got := srv.downloadedVersions(); len(got) != 0 {
		t.Fatalf("unexpected downloads %v", got)
	}
	if _, err := os.Stat(filepath.Join(homeDir, ".zshireki")); !os.IsNotExist(err) {
		t.Fatalf("install dir must not be created when no version resolves (stat err=%v)", err)
	}
}

func TestS09_InstallerBetaChannelPicksNewestPrerelease(t *testing.T) {
	srv := newFakeReleaseServer(t)
	homeDir := t.TempDir()

	run := runInstaller(t, srv, homeDir, "--channel", "beta", "--no-setup")
	requireInstallerExit(t, run, 0)
	requireDownloaded(t, srv, s09Beta)
	requireInstalledFiles(t, filepath.Join(homeDir, ".zshireki"))
}

func TestS09_InstallerBetaFallsBackToReleasesAtom(t *testing.T) {
	srv := newFakeReleaseServer(t)
	srv.setLatestMode(s09LatestAPIError)
	homeDir := t.TempDir()

	run := runInstaller(t, srv, homeDir, "--channel", "beta", "--no-setup")
	requireInstallerExit(t, run, 0)
	requireDownloaded(t, srv, s09Beta)
	requireInstalledFiles(t, filepath.Join(homeDir, ".zshireki"))
}

func TestS09_InstallerPinnedVersion(t *testing.T) {
	for _, arg := range []string{s09OlderStable, "v" + s09OlderStable} {
		t.Run(arg, func(t *testing.T) {
			srv := newFakeReleaseServer(t)
			homeDir := t.TempDir()

			run := runInstaller(t, srv, homeDir, "--channel", "beta", "--version", arg, "--no-setup")
			requireInstallerExit(t, run, 0)
			requireDownloaded(t, srv, s09OlderStable)
			requireInstalledFiles(t, filepath.Join(homeDir, ".zshireki"))
			for _, p := range srv.requests() {
				if strings.HasPrefix(p, "/api/") {
					t.Fatalf("--version must not query the releases API, got request %s", p)
				}
			}
		})
	}
}

func TestS09_InstallerChecksumMismatchLeavesInstallUntouched(t *testing.T) {
	srv := newFakeReleaseServer(t)
	homeDir := t.TempDir()
	installDir := filepath.Join(homeDir, ".zshireki")

	requireInstallerExit(t, runInstaller(t, srv, homeDir, "--version", s09OlderStable, "--no-setup"), 0)
	exe := filepath.Join(installDir, "bin", "zshireki")
	before, err := os.Stat(exe)
	if err != nil {
		t.Fatalf("stat installed binary: %v", err)
	}

	srv.setCorrupt(s09Stable)
	run := runInstaller(t, srv, homeDir, "--version", s09Stable, "--no-setup")
	requireInstallerExit(t, run, 1)
	if !strings.Contains(run.output, "SHA-256 mismatch") {
		t.Fatalf("missing checksum mismatch error:\n%s", run.output)
	}
	after, err := os.Stat(exe)
	if err != nil {
		t.Fatalf("installed binary removed after checksum failure: %v", err)
	}
	if !os.SameFile(before, after) {
		t.Fatalf("installed binary was replaced despite checksum mismatch")
	}
	requireInstalledFiles(t, installDir)
}

// The following cases call `zshireki setup --add-path` (contract §2.3/§2.6; exit 3 = manual step required).

func TestS09_InstallerFullSetupPutsBinaryOnPathAndActivatesCtrlR(t *testing.T) {
	srv := newFakeReleaseServer(t)
	homeDir := t.TempDir()
	writeSentinelZshrc(t, homeDir)

	run := runInstaller(t, srv, homeDir, "--version", s09Stable)
	requireInstallerExit(t, run, 0)
	requireDownloaded(t, srv, s09Stable)

	rc, err := os.ReadFile(filepath.Join(homeDir, ".zshrc"))
	if err != nil {
		t.Fatalf("read .zshrc: %v", err)
	}
	if strings.Count(string(rc), s09MarkerStart) != 1 || !strings.Contains(string(rc), ".zshireki/bin") {
		t.Fatalf(".zshrc lacks a single managed block with the installer PATH entry:\n%s", rc)
	}

	// The session PATH excludes the install dir (and the harness binary dir), so the
	// binary is only reachable through the PATH line written by `setup --add-path`.
	s := harness.StartSession(t, harness.SessionOptions{
		Rows:           24,
		Cols:           100,
		HomeDir:        homeDir,
		PreserveZshrc:  true,
		PathOverride:   s09MinimalPATH,
		HistoryFixture: "seed.zsh_history",
	})
	runShellCommand(t, s,
		`[[ ${commands[zshireki]} == $HOME/.zshireki/bin/zshireki ]] && print S09_PATH_OK || print S09_PATH_BAD`,
		"S09_PATH_OK")

	openPicker(t, s)
	s.Type("BASIC_RUN_OK_42")
	s.WaitFor("installer-configured search match", defaultTimeout, func(sc harness.Screen) bool {
		return strings.Contains(sc.FocusedText(), `echo "BASIC_RUN_OK_42"`)
	})
	s.SendKey(harness.KeyEnter)
	waitPickerClosed(t, s)
	if zle := s.DumpZLE(defaultTimeout); zle.Buffer != `echo "BASIC_RUN_OK_42"` {
		t.Fatalf("confirmed BUFFER = %q", zle.Buffer)
	}
}

func TestS09_InstallerRerunUpgradesWithoutDuplicateBlock(t *testing.T) {
	srv := newFakeReleaseServer(t)
	homeDir := t.TempDir()
	writeSentinelZshrc(t, homeDir)
	exe := filepath.Join(homeDir, ".zshireki", "bin", "zshireki")

	requireInstallerExit(t, runInstaller(t, srv, homeDir, "--version", s09OlderStable), 0)
	first, err := os.Stat(exe)
	if err != nil {
		t.Fatalf("stat first install: %v", err)
	}
	rcFirst, err := os.ReadFile(filepath.Join(homeDir, ".zshrc"))
	if err != nil {
		t.Fatalf("read .zshrc: %v", err)
	}

	run := runInstaller(t, srv, homeDir)
	requireInstallerExit(t, run, 0)
	second, err := os.Stat(exe)
	if err != nil {
		t.Fatalf("stat upgraded install: %v", err)
	}
	if os.SameFile(first, second) {
		t.Fatalf("re-running the installer did not replace the binary")
	}
	rcSecond, err := os.ReadFile(filepath.Join(homeDir, ".zshrc"))
	if err != nil {
		t.Fatalf("read .zshrc: %v", err)
	}
	if !bytes.Equal(rcFirst, rcSecond) {
		t.Fatalf("upgrade changed .zshrc:\n--- first\n%s\n--- second\n%s", rcFirst, rcSecond)
	}
	if n := strings.Count(string(rcSecond), s09MarkerStart); n != 1 {
		t.Fatalf(".zshrc has %d managed blocks after upgrade, want 1:\n%s", n, rcSecond)
	}
	if got := srv.downloadedVersions(); len(got) != 2 || got[1] != s09Stable {
		t.Fatalf("downloaded versions = %v, want [%s %s]", got, s09OlderStable, s09Stable)
	}
}

func TestS09_InstallerPropagatesManualSetupExitCode(t *testing.T) {
	srv := newFakeReleaseServer(t)
	homeDir := t.TempDir()
	legacy := s08BaseZshrc(homeDir) + `
zinit light-mode depth=1 wait lucid for \
    multisrc='*.plugin.zsh' \
        zthxxx/zsh-history-enquirer \
    blockf \
        zsh-users/zsh-completions
`
	if err := os.WriteFile(filepath.Join(homeDir, ".zshrc"), []byte(legacy), 0o644); err != nil {
		t.Fatalf("write legacy .zshrc: %v", err)
	}

	run := runInstaller(t, srv, homeDir, "--version", s09Stable)
	requireInstallerExit(t, run, 3)
	requireZshrcUnchanged(t, homeDir, []byte(legacy))
	requireInstalledFiles(t, filepath.Join(homeDir, ".zshireki"))
	if !strings.Contains(run.output, "zsh-history-enquirer") {
		t.Fatalf("manual guidance should reference the legacy plugin:\n%s", run.output)
	}
}
