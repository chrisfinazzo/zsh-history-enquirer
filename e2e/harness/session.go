package harness

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"text/template"
	"time"

	"charm.land/cvt"
	"github.com/creack/pty"
)

// Event represents a single timestamped interaction recorded in events.jsonl.
type Event struct {
	Timestamp string `json:"ts"`
	Kind      string `json:"kind"`
	Detail    string `json:"detail,omitempty"`
	Data      string `json:"data,omitempty"`
}

// ZLEState holds the exact Zsh Line Editor buffer and cursor state captured by
// the silent _e2e_dump_zle diagnostic widget.
type ZLEState struct {
	LBuffer string
	RBuffer string
	Buffer  string
	Cursor  int
	Keymap  string
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (lw *lockedWriter) Write(p []byte) (int, error) {
	lw.mu.Lock()
	defer lw.mu.Unlock()
	return lw.w.Write(p)
}

// Session drives a real interactive `zsh -il` process attached to a PTY and
// mirrored through a concurrent charm.land/cvt virtual terminal emulator.
type Session struct {
	t         testing.TB
	envCfg    EnvConfig
	homeDir   string
	histFile  string
	stateFile string

	cmd    *exec.Cmd
	ptmx   *os.File
	writer *lockedWriter
	emu    *cvt.SafeEmulator

	mu             sync.Mutex
	rawBytes       []byte
	lastOutputAt   time.Time
	lastActivityAt time.Time
	outputSeq      uint64
	updateCh       chan struct{}
	events         []Event

	readDone    chan struct{}
	reverseDone chan struct{}
	waitDone    chan struct{}
	closeOnce   sync.Once
}

type zshrcTemplateData struct {
	HomeDir             string
	HistFile            string
	SkipDefaultHistFile bool
	BinaryPath          string
	InitBinaryCmd       string
	PluginPath          string
	PromptExpr          string
	StateFile           string
	ViMode              bool
	InitMode            string
	ExtraZshrc          string
}

// StartSession creates an isolated HOME/ZDOTDIR in t.TempDir(), starts a real
// `zsh -il` inside a PTY with the mandatory cvt reverse I/O pump, registers
// failure-artifact cleanup, and waits for the initial shell prompt.
func StartSession(t testing.TB, opts SessionOptions) *Session {
	t.Helper()

	if opts.Rows == 0 {
		opts.Rows = 24
	}
	if opts.Cols == 0 {
		opts.Cols = 80
	}
	if opts.Prompt == "" {
		opts.Prompt = DefaultPrompt
	}
	if opts.InitMode == "" {
		opts.InitMode = InitEval
	}

	envCfg := LoadEnvConfig()
	homeDir := opts.HomeDir
	if homeDir == "" {
		homeDir = t.TempDir()
	}
	histFile := filepath.Join(homeDir, ".zsh_history")
	stateFile := filepath.Join(homeDir, ".zle_state")

	if err := writeHistoryFixture(envCfg, opts, histFile); err != nil {
		t.Fatalf("prepare history fixture: %v", err)
	}

	binDir := filepath.Dir(envCfg.BinaryPath)
	pathEnv := opts.PathOverride
	if pathEnv == "" {
		basePath := os.Getenv("PATH")
		if basePath == "" {
			basePath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
		}
		if !pathContainsDir(basePath, binDir) {
			pathEnv = binDir + ":" + basePath
		} else {
			pathEnv = basePath
		}
	}

	initBinaryCmd := opts.InitBinaryCmd
	if initBinaryCmd == "" {
		if pathContainsDir(pathEnv, binDir) && filepath.Base(envCfg.BinaryPath) == "zshireki" {
			initBinaryCmd = "zshireki"
		} else {
			initBinaryCmd = fmt.Sprintf("%q", envCfg.BinaryPath)
		}
	}

	if !opts.PreserveZshrc {
		if err := renderZshrc(envCfg, zshrcTemplateData{
			HomeDir:             homeDir,
			HistFile:            histFile,
			SkipDefaultHistFile: opts.SkipDefaultHistFile,
			BinaryPath:          envCfg.BinaryPath,
			InitBinaryCmd:       initBinaryCmd,
			PluginPath:          envCfg.PluginPath,
			PromptExpr:          zshQuote(opts.Prompt),
			StateFile:           stateFile,
			ViMode:              opts.ViMode,
			InitMode:            string(opts.InitMode),
			ExtraZshrc:          opts.ExtraZshrc,
		}); err != nil {
			t.Fatalf("render .zshrc: %v", err)
		}
	}

	zshPath, err := exec.LookPath("zsh")
	if err != nil {
		t.Fatalf("locate zsh binary: %v", err)
	}

	envHistFile := histFile
	if opts.SkipDefaultHistFile {
		envHistFile = ""
	}

	if err := writeLoginProfile(homeDir, envHistFile, pathEnv); err != nil {
		t.Fatalf("write isolated .zprofile: %v", err)
	}

	cmd := exec.Command(zshPath, "-il")
	cmd.Dir = homeDir
	cmd.Env = buildIsolatedEnv(homeDir, envHistFile, pathEnv, opts.Env)

	emu := cvt.NewSafeEmulator(int(opts.Cols), int(opts.Rows))
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{
		Rows: opts.Rows,
		Cols: opts.Cols,
	})
	if err != nil {
		_ = emu.Close()
		t.Fatalf("start zsh in pty: %v", err)
	}

	now := time.Now()
	s := &Session{
		t:              t,
		envCfg:         envCfg,
		homeDir:        homeDir,
		histFile:       histFile,
		stateFile:      stateFile,
		cmd:            cmd,
		ptmx:           ptmx,
		writer:         &lockedWriter{w: ptmx},
		emu:            emu,
		lastOutputAt:   now,
		lastActivityAt: now,
		updateCh:       make(chan struct{}),
		readDone:       make(chan struct{}),
		reverseDone:    make(chan struct{}),
		waitDone:       make(chan struct{}),
	}
	s.recordEvent("start", fmt.Sprintf("rows=%d cols=%d target=%s fixture=%s init=%s vi=%t",
		opts.Rows, opts.Cols, envCfg.Target, opts.HistoryFixture, opts.InitMode, opts.ViMode), "")

	// Reap the child process in one dedicated goroutine so Wait is called exactly once.
	go func() {
		_ = cmd.Wait()
		close(s.waitDone)
	}()

	// Mandatory reverse I/O pump BEFORE starting the ptmx -> emu reader:
	// drains cvt's internal unbuffered io.Pipe for DSR (\x1b[6n]) and DA1 (\x1b[c])
	// replies so emu.Write can never deadlock.
	go func() {
		defer close(s.reverseDone)
		_, _ = io.Copy(s.writer, s.emu)
	}()

	// Forward PTY output pump: feeds cvt emulator, captures verbatim raw bytes,
	// and wakes WaitFor/WaitQuiescent observers.
	go s.readLoop()

	t.Cleanup(func() {
		if t.Failed() {
			s.writeFailureArtifacts()
		}
		s.Close()
	})

	// Wait until the initial Zsh prompt line has rendered and stabilized.
	readyNeedle := opts.PromptReadyNeedle
	if readyNeedle == "" {
		readyNeedle = promptReadyNeedle(opts.Prompt)
	}
	s.WaitFor("initial zsh prompt", 8*time.Second, func(scr Screen) bool {
		return scr.Contains(readyNeedle)
	})
	s.WaitQuiescent(80*time.Millisecond, 1500*time.Millisecond)

	return s
}

func (s *Session) readLoop() {
	defer close(s.readDone)
	buf := make([]byte, 32*1024)
	for {
		n, err := s.ptmx.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])

			// Write into the VT emulator before publishing lastOutputAt / updateCh
			// so woken waiters observe the updated screen grid immediately.
			_, _ = s.emu.Write(chunk)

			s.mu.Lock()
			s.rawBytes = append(s.rawBytes, chunk...)
			s.lastOutputAt = time.Now()
			s.outputSeq++
			close(s.updateCh)
			s.updateCh = make(chan struct{})
			s.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

// HomeDir returns the per-test isolated HOME/ZDOTDIR directory.
func (s *Session) HomeDir() string {
	return s.homeDir
}

// HistFile returns the per-test isolated HISTFILE path.
func (s *Session) HistFile() string {
	return s.histFile
}

// BinaryPath returns the resolved path to the zshireki binary under test.
func (s *Session) BinaryPath() string {
	return s.envCfg.BinaryPath
}

func (s *Session) markActivity() {
	s.mu.Lock()
	s.lastActivityAt = time.Now()
	s.mu.Unlock()
}

// Send writes raw bytes directly to the PTY master.
func (s *Session) Send(data []byte) {
	s.t.Helper()
	if len(data) == 0 {
		return
	}
	s.recordEvent("send", fmt.Sprintf("len=%d", len(data)), fmt.Sprintf("%q", string(data)))
	if _, err := s.writer.Write(data); err != nil {
		s.t.Fatalf("pty write (%q): %v", string(data), err)
	}
	s.markActivity()
}

// Type sends UTF-8 text to the PTY master.
func (s *Session) Type(text string) {
	s.t.Helper()
	s.recordEvent("type", "", text)
	if _, err := s.writer.Write([]byte(text)); err != nil {
		s.t.Fatalf("pty type (%q): %v", text, err)
	}
	s.markActivity()
}

// SendKey sends a single logical key's VT/ANSI escape sequence atomically.
func (s *Session) SendKey(k Key) {
	s.t.Helper()
	seq := k.Bytes()
	if len(seq) == 0 {
		s.t.Fatalf("unknown key %d", k)
	}
	s.recordEvent("key", k.String(), fmt.Sprintf("%q", string(seq)))
	if _, err := s.writer.Write(seq); err != nil {
		s.t.Fatalf("pty send key %s: %v", k.String(), err)
	}
	s.markActivity()
}

// SendBracketedPaste sends payload wrapped explicitly in \x1b[200~ ... \x1b[201~.
func (s *Session) SendBracketedPaste(payload string) {
	s.t.Helper()
	seq := BracketedPasteBytes(payload)
	s.recordEvent("bracketed_paste", fmt.Sprintf("len=%d", len(payload)), fmt.Sprintf("%q", payload))
	if _, err := s.writer.Write(seq); err != nil {
		s.t.Fatalf("pty send bracketed paste: %v", err)
	}
	s.markActivity()
}

// PasteThroughTerminal asks the cvt emulator to emit a paste event using its
// live DECSET ?2004 (ModeBracketedPaste) state. If the shell failed to restore
// bracketed paste mode, the emulator sends raw unbracketed bytes instead.
func (s *Session) PasteThroughTerminal(payload string) {
	s.t.Helper()
	s.recordEvent("terminal_paste", fmt.Sprintf("len=%d", len(payload)), fmt.Sprintf("%q", payload))
	s.emu.Paste(payload)
	s.markActivity()
}

// Resize updates the virtual terminal emulator dimensions and the PTY kernel
// window size (triggering SIGWINCH), records input activity, waits for PTY
// output quiescence (at least 120ms quiet, capped at 2.5s), and returns the
// settled screen snapshot.
func (s *Session) Resize(rows, cols uint16) Screen {
	s.t.Helper()
	s.ResizeImmediate(rows, cols)
	return s.WaitQuiescent(120*time.Millisecond, 2500*time.Millisecond)
}

// ResizeImmediate updates the virtual terminal emulator dimensions and PTY
// kernel window size without waiting for output quiescence, simulating rapid
// continuous drag-resize streams where in-flight frames race with SIGWINCH.
func (s *Session) ResizeImmediate(rows, cols uint16) {
	s.t.Helper()
	s.recordEvent("resize", fmt.Sprintf("rows=%d cols=%d", rows, cols), "")

	// Resize the VT emulator before issuing TIOCSWINSZ so SIGWINCH redraw bytes
	// land directly into the updated grid dimensions.
	s.emu.Resize(int(cols), int(rows))
	if err := pty.Setsize(s.ptmx, &pty.Winsize{Rows: rows, Cols: cols}); err != nil {
		s.t.Fatalf("pty Setsize(%d, %d): %v", rows, cols, err)
	}
	s.markActivity()
}

// Screen captures an immutable snapshot of the current VT screen grid.
func (s *Session) Screen() Screen {
	return snapshotFromEmulator(s.emu)
}

// WaitFor blocks until pred(Screen) returns true or timeout expires.
func (s *Session) WaitFor(label string, timeout time.Duration, pred func(Screen) bool) Screen {
	s.t.Helper()
	s.recordEvent("wait_start", label, timeout.String())

	deadline := time.NewTimer(timeout)
	defer deadline.Stop()

	poll := time.NewTicker(25 * time.Millisecond)
	defer poll.Stop()

	var last Screen
	for {
		// Subscribe to updateCh BEFORE snapshotting so no update is missed.
		s.mu.Lock()
		ch := s.updateCh
		s.mu.Unlock()

		last = s.Screen()
		if pred(last) {
			s.recordEvent("wait_ok", label, "")
			return last
		}

		select {
		case <-ch:
		case <-poll.C:
		case <-deadline.C:
			last = s.Screen()
			if pred(last) {
				s.recordEvent("wait_ok", label, "")
				return last
			}
			s.recordEvent("wait_timeout", label, "")
			s.t.Fatalf("WaitFor(%q) timed out after %v\n%s", label, timeout, last.Dump())
			return last
		}
	}
}

// WaitQuiescent waits until at least minQuiet has elapsed since the latest of
// this call's start time, the last received PTY output, and the last input
// activity, bounded by maxWait, then returns the settled screen snapshot.
func (s *Session) WaitQuiescent(minQuiet, maxWait time.Duration) Screen {
	s.t.Helper()
	s.recordEvent("wait_quiescent", fmt.Sprintf("min=%v max=%v", minQuiet, maxWait), "")

	startTime := time.Now()
	maxTimer := time.NewTimer(maxWait)
	defer maxTimer.Stop()

	latestAnchor := func() (time.Time, chan struct{}) {
		s.mu.Lock()
		anchor := startTime
		if s.lastOutputAt.After(anchor) {
			anchor = s.lastOutputAt
		}
		if s.lastActivityAt.After(anchor) {
			anchor = s.lastActivityAt
		}
		ch := s.updateCh
		s.mu.Unlock()
		return anchor, ch
	}

	for {
		anchor, ch := latestAnchor()
		elapsed := time.Since(anchor)
		if elapsed >= minQuiet {
			return s.Screen()
		}

		remaining := minQuiet - elapsed
		quietTimer := time.NewTimer(remaining)
		select {
		case <-ch:
			quietTimer.Stop()
		case <-quietTimer.C:
			curAnchor, _ := latestAnchor()
			if time.Since(curAnchor) >= minQuiet {
				return s.Screen()
			}
		case <-maxTimer.C:
			quietTimer.Stop()
			return s.Screen()
		}
	}
}

// RawOffset returns the current byte length of the captured PTY output stream.
func (s *Session) RawOffset() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rawBytes)
}

// RawOutputSince returns a copy of all PTY output bytes captured since offset.
func (s *Session) RawOutputSince(offset int) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if offset < 0 {
		offset = 0
	}
	if offset >= len(s.rawBytes) {
		return nil
	}
	out := make([]byte, len(s.rawBytes)-offset)
	copy(out, s.rawBytes[offset:])
	return out
}

// DumpZLE triggers the silent _e2e_dump_zle widget (Ctrl+X Ctrl+Z) and returns
// the exact LBUFFER, RBUFFER, BUFFER, CURSOR, and KEYMAP from Zsh without
// executing the command line.
func (s *Session) DumpZLE(timeout time.Duration) ZLEState {
	s.t.Helper()
	_ = os.Remove(s.stateFile)
	s.recordEvent("dump_zle", "", "")

	// Send Ctrl+X followed by Ctrl+Z as a single atomic write so ZLE dispatches
	// _e2e_dump_zle cleanly in emacs, viins, and vicmd keymaps.
	if _, err := s.writer.Write([]byte{0x18, 0x1a}); err != nil {
		s.t.Fatalf("trigger _e2e_dump_zle: %v", err)
	}

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(s.stateFile)
		if err == nil {
			parts := bytes.Split(data, []byte{0})
			if len(parts) == 5 {
				cursor, convErr := strconv.Atoi(string(parts[3]))
				if convErr != nil {
					s.t.Fatalf("parse ZLE cursor %q: %v", string(parts[3]), convErr)
				}
				state := ZLEState{
					LBuffer: string(parts[0]),
					RBuffer: string(parts[1]),
					Buffer:  string(parts[2]),
					Cursor:  cursor,
					Keymap:  string(parts[4]),
				}
				s.recordEvent("dump_zle_ok", fmt.Sprintf("cursor=%d keymap=%s", state.Cursor, state.Keymap), state.Buffer)
				return state
			}
		}
		time.Sleep(15 * time.Millisecond)
	}

	s.t.Fatalf("DumpZLE timed out after %v\n%s", timeout, s.Screen().Dump())
	return ZLEState{}
}

// Close tears down the emulator, PTY master, child Zsh process group, and I/O
// pumps safely and idempotently.
func (s *Session) Close() {
	s.closeOnce.Do(func() {
		_ = s.emu.Close()
		_ = s.ptmx.Close()

		select {
		case <-s.waitDone:
		case <-time.After(1 * time.Second):
			if s.cmd.Process != nil {
				// pty.StartWithSize sets Setsid=true, so -pid targets the whole session group.
				_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
				_ = s.cmd.Process.Kill()
			}
			select {
			case <-s.waitDone:
			case <-time.After(2 * time.Second):
			}
		}

		<-s.reverseDone
		<-s.readDone
	})
}

func (s *Session) recordEvent(kind, detail, data string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, Event{
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Kind:      kind,
		Detail:    detail,
		Data:      data,
	})
}

func (s *Session) writeFailureArtifacts() {
	dirName := sanitizeArtifactName(s.t.Name())
	baseDir := s.envCfg.ArtifactDir
	if baseDir == "" {
		baseDir = filepath.Join(os.TempDir(), "zshireki-e2e-artifacts")
	}
	outDir := filepath.Join(baseDir, dirName)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		// Fall back to /tmp if bind-mounted artifact dir is unwritable under non-root UID.
		fallback := filepath.Join(os.TempDir(), "zshireki-e2e-artifacts", dirName)
		if mkErr := os.MkdirAll(fallback, 0o755); mkErr != nil {
			s.t.Logf("warning: unable to create artifact dir %s (%v) or fallback %s (%v)", outDir, err, fallback, mkErr)
			return
		}
		outDir = fallback
	}

	scr := s.Screen()
	_ = os.WriteFile(filepath.Join(outDir, "screen.txt"), []byte(scr.Dump()), 0o644)

	s.mu.Lock()
	rawCopy := make([]byte, len(s.rawBytes))
	copy(rawCopy, s.rawBytes)
	eventsCopy := make([]Event, len(s.events))
	copy(eventsCopy, s.events)
	s.mu.Unlock()

	_ = os.WriteFile(filepath.Join(outDir, "raw.bin"), rawCopy, 0o644)

	var evBuf bytes.Buffer
	enc := json.NewEncoder(&evBuf)
	for _, ev := range eventsCopy {
		_ = enc.Encode(ev)
	}
	_ = os.WriteFile(filepath.Join(outDir, "events.jsonl"), evBuf.Bytes(), 0o644)
	s.t.Logf("wrote failure diagnostics to %s", outDir)
}

func writeHistoryFixture(cfg EnvConfig, opts SessionOptions, dst string) error {
	if opts.HistoryBytes != nil {
		return os.WriteFile(dst, opts.HistoryBytes, 0o600)
	}
	if opts.HistoryFixture == "" {
		if opts.SkipDefaultHistFile {
			return nil
		}
		return os.WriteFile(dst, nil, 0o600)
	}
	src := filepath.Join(cfg.TestdataDir, "history", opts.HistoryFixture)
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("read fixture %s: %w", src, err)
	}
	return os.WriteFile(dst, data, 0o600)
}

func renderZshrc(cfg EnvConfig, data zshrcTemplateData) error {
	tmplPath := filepath.Join(cfg.TestdataDir, "zshrc.template")
	raw, err := os.ReadFile(tmplPath)
	if err != nil {
		return fmt.Errorf("read template %s: %w", tmplPath, err)
	}
	tmpl, err := template.New("zshrc").Parse(string(raw))
	if err != nil {
		return fmt.Errorf("parse template %s: %w", tmplPath, err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return fmt.Errorf("execute template: %w", err)
	}
	return os.WriteFile(filepath.Join(data.HomeDir, ".zshrc"), buf.Bytes(), 0o600)
}

// writeLoginProfile re-asserts the isolated HOME, PATH and HISTFILE after the
// system login profile: OpenWrt's /etc/profile resets HOME and HISTFILE, and
// Alpine/OpenWrt reset PATH, which would otherwise point sessions at the host
// user's real home directory.
func writeLoginProfile(homeDir, histFile, pathEnv string) error {
	var b strings.Builder
	b.WriteString("export HOME=" + zshQuote(homeDir) + "\n")
	b.WriteString("export PATH=" + zshQuote(pathEnv) + "\n")
	if histFile != "" {
		b.WriteString("export HISTFILE=" + zshQuote(histFile) + "\n")
	} else {
		b.WriteString("unset HISTFILE\n")
	}
	return os.WriteFile(filepath.Join(homeDir, ".zprofile"), []byte(b.String()), 0o600)
}

func buildIsolatedEnv(homeDir, histFile, pathEnv string, extra map[string]string) []string {
	envMap := map[string]string{
		"HOME":    homeDir,
		"ZDOTDIR": homeDir,
		"PATH":    pathEnv,
		"TERM":    "xterm-256color",
		"LANG":    "C.UTF-8",
		"LC_ALL":  "C.UTF-8",
		"USER":    envOrDefault("USER", "tester"),
		"SHELL":   "/bin/zsh",
	}
	if histFile != "" {
		envMap["HISTFILE"] = histFile
	}
	for k, v := range extra {
		if v == "" {
			delete(envMap, k)
			continue
		}
		envMap[k] = v
	}

	out := make([]string, 0, len(envMap))
	for k, v := range envMap {
		out = append(out, k+"="+v)
	}
	return out
}

func pathContainsDir(pathEnv, dir string) bool {
	if dir == "" {
		return false
	}
	cleanDir := filepath.Clean(dir)
	for entry := range strings.SplitSeq(pathEnv, ":") {
		if filepath.Clean(entry) == cleanDir {
			return true
		}
	}
	return false
}

// zshQuote formats s as a Zsh ANSI-C single-quoted literal ($'...') so embedded
// newlines, single quotes, and backslashes pass safely into PROMPT.
func zshQuote(s string) string {
	var b strings.Builder
	b.WriteString("$'")
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '\'':
			b.WriteString(`\'`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('\'')
	return b.String()
}

func promptReadyNeedle(prompt string) string {
	lines := strings.Split(prompt, "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if last == "" {
		return strings.TrimSpace(prompt)
	}
	return last
}

func sanitizeArtifactName(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}

// Exited reports whether the underlying Zsh process has terminated.
func (s *Session) Exited() bool {
	select {
	case <-s.waitDone:
		return true
	default:
		return false
	}
}
