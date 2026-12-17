package config

import "github.com/zthxxx/zshireki/internal/theme"

const (
	// DefaultLimit is the default maximum number of visible candidate rows.
	DefaultLimit = 15

	// ExitConfirm signals that a candidate command was confirmed.
	ExitConfirm = 0
	// ExitCancel signals that search was canceled or confirmed with no matches.
	ExitCancel = 1
	// ExitError signals a CLI usage or runtime error.
	ExitError = 2
	// ExitManualAction signals that `zshireki setup` changed nothing and printed
	// manual guidance. It differs from ExitError so callers such as install.sh can
	// tell it apart from older binaries rejecting unknown setup flags.
	ExitManualAction = 3
)

// Action selects the top-level execution mode requested by CLI invocation.
type Action uint8

const (
	// ActionSearch launches the interactive inline history search TUI.
	ActionSearch Action = iota
	// ActionInitZsh prints the Zsh ZLE integration script.
	ActionInitZsh
	// ActionSetup configures or removes zshireki integration in ~/.zshrc.
	ActionSetup
	// ActionUninstallSelf removes zshireki's ~/.zshrc block and, for install.sh
	// layouts, its binary and widget.
	ActionUninstallSelf
	// ActionVersion prints build version information.
	ActionVersion
	// ActionHelp prints CLI usage documentation.
	ActionHelp
)

// SetupOptions holds flags specific to `zshireki setup`.
type SetupOptions struct {
	PluginPath string
	ZshrcPath  string
	Uninstall  bool
	DryRun     bool
	BestEffort bool
	Quiet      bool
}

// Options holds resolved runtime configuration parsed from CLI flags and environment.
type Options struct {
	Query               string
	HistoryFile         string
	PromptPrefix        string
	Setup               *SetupOptions
	Limit               int
	Action              Action
	HistoryFileExplicit bool
	NoColor             bool
	AltScreen           bool
	// Theme selects the color palette; the zero value is theme.Auto.
	Theme     theme.Mode
	Debug     bool
	PromptSet bool
}
