package harness

import (
	"os"
	"path/filepath"
)

// DefaultPrompt is the single-line ASCII prompt used by isolated E2E shells
// when SessionOptions.Prompt is empty.
const DefaultPrompt = "ZPROMPT> "

// InitMode controls how the isolated .zshrc activates zshireki.
type InitMode string

const (
	// InitEval activates zshireki via `eval "$(zshireki init zsh)"`.
	InitEval InitMode = "eval"
	// InitPlugin activates zshireki by sourcing E2E_PLUGIN.
	InitPlugin InitMode = "plugin"
	// InitNone skips automatic activation so tests can drive initialization manually.
	InitNone InitMode = "none"
)

// EnvConfig holds container/runtime paths injected via environment variables
// (aligned with Taskfile.yml's ci:e2e:run contract).
type EnvConfig struct {
	Target        string
	BinaryPath    string
	PluginPath    string
	TestdataDir   string
	NpmScriptsDir string
	InstallScript string
	ArtifactDir   string
}

// LoadEnvConfig resolves runtime paths from environment variables with safe
// fallbacks for local runs.
func LoadEnvConfig() EnvConfig {
	cfg := EnvConfig{
		Target:        envOrDefault("E2E_TARGET", "local"),
		BinaryPath:    envOrDefault("E2E_BINARY", "/usr/local/bin/zshireki"),
		PluginPath:    envOrDefault("E2E_PLUGIN", "/e2e/plugin/zshireki.plugin.zsh"),
		TestdataDir:   envOrDefault("E2E_TESTDATA", "/e2e/testdata"),
		NpmScriptsDir: envOrDefault("E2E_NPM_SCRIPTS", "/e2e/npm-scripts"),
		InstallScript: envOrDefault("E2E_INSTALL_SCRIPT", "/e2e/install.sh"),
		ArtifactDir:   envOrDefault("E2E_ARTIFACT_DIR", "/e2e/artifacts"),
	}

	// Fallback to workspace-relative paths when executed directly on host.
	if wd, wdErr := os.Getwd(); wdErr == nil {
		if _, err := os.Stat(cfg.TestdataDir); err != nil {
			localTestdata := filepath.Join(wd, "testdata")
			if _, stErr := os.Stat(localTestdata); stErr == nil {
				cfg.TestdataDir = localTestdata
			}
		}
		if _, err := os.Stat(cfg.NpmScriptsDir); err != nil {
			localScripts := filepath.Join(wd, "..", "npm-workspace", "zshireki", "scripts")
			if _, stErr := os.Stat(localScripts); stErr == nil {
				cfg.NpmScriptsDir = localScripts
			}
		}
		if _, err := os.Stat(cfg.InstallScript); err != nil {
			localInstaller := filepath.Join(wd, "..", "install.sh")
			if _, stErr := os.Stat(localInstaller); stErr == nil {
				cfg.InstallScript = localInstaller
			}
		}
	}

	return cfg
}

// SessionOptions configures a single isolated interactive `zsh -il` PTY session.
type SessionOptions struct {
	Rows           uint16
	Cols           uint16
	HistoryFixture string
	HistoryBytes   []byte
	Env            map[string]string
	Prompt         string
	// PromptReadyNeedle overrides the literal substring awaited on screen to
	// confirm the initial Zsh prompt has rendered. Set this when Prompt uses Zsh
	// percent escapes (e.g. %F{cyan}) or prompt_subst expansions whose rendered
	// text differs from the raw Prompt template string.
	PromptReadyNeedle string
	InitMode          InitMode
	ViMode            bool
	ExtraZshrc        string
	PathOverride      string
	// InitBinaryCmd overrides the command invoked inside `eval "$(... init zsh)"`.
	// When empty, "zshireki" is used if the binary directory is on PATH,
	// otherwise BinaryPath is used.
	InitBinaryCmd string
	// SkipDefaultHistFile omits default HISTFILE export from process env and
	// .zshrc, and skips creating an empty ~/.zsh_history when no history fixture
	// or bytes are provided.
	SkipDefaultHistFile bool
	// HomeDir overrides the per-test isolated HOME/ZDOTDIR when non-empty.
	HomeDir string
	// PreserveZshrc skips rendering zshrc.template so pre-existing .zshrc files
	// (including symlinked or `zshireki setup`-managed configs) are booted as-is.
	PreserveZshrc bool
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
