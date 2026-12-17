package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/spf13/pflag"

	"github.com/zthxxx/zshireki/internal/app"
	"github.com/zthxxx/zshireki/internal/config"
	"github.com/zthxxx/zshireki/internal/setup"
	"github.com/zthxxx/zshireki/internal/shell"
	"github.com/zthxxx/zshireki/internal/theme"
	"github.com/zthxxx/zshireki/internal/tty"
	"github.com/zthxxx/zshireki/internal/version"
)

const usageText = `zshireki — lightweight inline Zsh history search widget

Usage:
  zshireki [flags] [-- <query>]
  zshireki init zsh
  zshireki setup [flags]
  zshireki uninstall-self [flags]

Commands:
  init zsh        Print the Zsh widget script (for packagers; never eval it in .zshrc)
  setup           Configure ~/.zshrc to source the installed widget file (symlink-safe, idempotent)
  uninstall-self  Remove zshireki: its ~/.zshrc block, and the binary and widget for install.sh installs

Flags:
  -f, --history-file <path>   Path to Zsh history file (default $HISTFILE or ~/.zsh_history)
  -n, --limit <int>           Maximum visible candidate rows (default 15, env ZSHIREKI_LIMIT)
      --alt-screen            Render in terminal alternate screen buffer (env ZSHIREKI_ALT_SCREEN=1)
      --no-color              Disable all ANSI SGR styling
      --theme <mode>          Color palette: auto, dark or light (default auto, env ZSHIREKI_THEME)
      --debug                 Enable diagnostic logging to stderr
  -v, --version               Print version information and exit
  -h, --help                  Print this help message and exit

Setup Flags (zshireki setup):
      --plugin <path>         Explicit path to static Zsh widget script
      --zshrc <path>          Explicit path to target .zshrc (default $ZDOTDIR/.zshrc or ~/.zshrc)
      --dry-run               Preview changes without writing any files
      --best-effort           Exit 0 when manual action is required (guidance is still printed)
      --quiet                 Suppress informational output

Setup Behavior:
  Writes one managed block that sources the installed widget file (no
  subprocess at shell startup, no PATH changes), placed after Oh My Zsh /
  Zinit / Antigen load.
  Legacy zsh-history-enquirer entries and single-line subprocess loaders are
  disabled automatically; anything else stops setup without writing files and
  prints step-by-step manual guidance (also when .zshrc is not writable).

Uninstall Flags (zshireki uninstall-self):
      --zshrc <path>          Explicit path to target .zshrc (default $ZDOTDIR/.zshrc or ~/.zshrc)
      --dry-run               Preview removals without changing anything
      --best-effort           Exit 0 when manual action is required (guidance is still printed)
      --quiet                 Suppress informational output

Uninstall Behavior:
  Removes the managed ~/.zshrc block (and setup leftovers), then deletes the
  binary and widget of an install.sh installation. Homebrew and npm keep their
  files and print the package-manager uninstall command. Nothing is deleted
  when ~/.zshrc cannot be cleaned first.

Setup Exit Codes (setup and uninstall-self):
  0  configured, already configured, removed, or nothing to remove
  2  error (including invalid setup flags)
  3  manual action required; no files were changed (0 with --best-effort)

Environment:
  HISTFILE             Default history file path when --history-file is omitted
  ZSHIREKI_LIMIT       Default maximum visible candidate rows when --limit is omitted
  ZSHIREKI_ALT_SCREEN  When set to 1, renders in terminal alternate screen buffer
  ZSHIREKI_THEME       Color palette when --theme is omitted: auto (ask the terminal
                       for its background color), dark or light
  NO_COLOR             When set and non-empty, disables all ANSI SGR output
  ZSHIREKI_DEBUG       When set to 1, enables diagnostic logging to stderr
`

// Main executes zshireki using process arguments and standard I/O streams,
// returning the process exit code.
func Main() int {
	return Execute(os.Args[1:], tty.DefaultIOStreams())
}

// ParseArgs parses CLI arguments and relevant environment variables into
// resolved runtime Options. Subcommand routing ("init zsh", "setup") is only
// evaluated when args[0] literally matches prior to any "--" option terminator.
func ParseArgs(args []string, stderr io.Writer) (config.Options, error) {
	if len(args) > 0 && args[0] == "init" {
		return parseInitArgs(args[1:])
	}
	if len(args) > 0 && args[0] == "setup" {
		return parseSetupArgs(args[1:], stderr)
	}
	if len(args) > 0 && args[0] == "uninstall-self" {
		return parseUninstallSelfArgs(args[1:], stderr)
	}

	fs := pflag.NewFlagSet("zshireki", pflag.ContinueOnError)
	if stderr == nil {
		fs.SetOutput(io.Discard)
	} else {
		fs.SetOutput(stderr)
	}

	historyFile := fs.StringP("history-file", "f", "", "path to Zsh history file")
	limit := fs.IntP("limit", "n", config.DefaultLimit, "maximum visible candidate rows")
	showVersion := fs.BoolP("version", "v", false, "print version information and exit")
	showHelp := fs.BoolP("help", "h", false, "print help message and exit")
	noColor := fs.Bool("no-color", false, "disable ANSI SGR styling")
	themeFlag := fs.String("theme", "", "color palette: auto, dark or light")
	altScreen := fs.Bool("alt-screen", false, "render in terminal alternate screen buffer")
	debug := fs.Bool("debug", false, "enable diagnostic logging to stderr")

	if err := fs.Parse(args); err != nil {
		return config.Options{}, err
	}

	if *showHelp {
		return config.Options{
			Action: config.ActionHelp,
			Limit:  config.DefaultLimit,
		}, nil
	}
	if *showVersion {
		return config.Options{
			Action: config.ActionVersion,
			Limit:  config.DefaultLimit,
		}, nil
	}

	historyFileExplicit := fs.Changed("history-file")
	if historyFileExplicit && *historyFile == "" {
		return config.Options{}, fmt.Errorf("--history-file must not be empty")
	}

	resolvedLimit, err := resolveLimit(*limit, fs.Changed("limit"))
	if err != nil {
		return config.Options{}, err
	}

	var query string
	pos := fs.Args()
	switch len(pos) {
	case 0:
		query = ""
	case 1:
		// Preserve single positional argument verbatim (including leading/trailing
		// spaces and embedded newlines passed from ZLE "$LBUFFER").
		query = pos[0]
	default:
		query = strings.Join(pos, " ")
	}

	themeMode, err := resolveTheme(*themeFlag, fs.Changed("theme"))
	if err != nil {
		return config.Options{}, err
	}

	promptSetVal, hasPromptSet := os.LookupEnv("ZSHIREKI_PROMPT_SET")
	promptSet := hasPromptSet && promptSetVal != "" && promptSetVal != "0"

	return config.Options{
		Action:              config.ActionSearch,
		Query:               query,
		HistoryFile:         *historyFile,
		HistoryFileExplicit: historyFileExplicit,
		Limit:               resolvedLimit,
		NoColor:             *noColor || os.Getenv("NO_COLOR") != "",
		Theme:               themeMode,
		AltScreen:           *altScreen || os.Getenv("ZSHIREKI_ALT_SCREEN") == "1",
		Debug:               *debug || os.Getenv("ZSHIREKI_DEBUG") == "1",
		PromptPrefix:        os.Getenv("ZSHIREKI_PROMPT"),
		PromptSet:           promptSet,
	}, nil
}

// resolveTheme prefers --theme over ZSHIREKI_THEME; both default to auto.
func resolveTheme(flagValue string, flagChanged bool) (theme.Mode, error) {
	if flagChanged {
		mode, err := theme.ParseMode(flagValue)
		if err != nil {
			return theme.Auto, fmt.Errorf("--theme: %w", err)
		}
		return mode, nil
	}
	mode, err := theme.ParseMode(os.Getenv("ZSHIREKI_THEME"))
	if err != nil {
		return theme.Auto, fmt.Errorf("ZSHIREKI_THEME: %w", err)
	}
	return mode, nil
}

func resolveLimit(flagLimit int, flagChanged bool) (int, error) {
	if flagChanged {
		if flagLimit <= 0 {
			return 0, fmt.Errorf("--limit must be positive, got %d", flagLimit)
		}
		return flagLimit, nil
	}

	if envVal := os.Getenv("ZSHIREKI_LIMIT"); envVal != "" {
		parsed, err := strconv.Atoi(envVal)
		if err != nil || parsed <= 0 {
			return 0, fmt.Errorf("ZSHIREKI_LIMIT must be a positive integer, got %q", envVal)
		}
		return parsed, nil
	}

	return flagLimit, nil
}

func parseInitArgs(rest []string) (config.Options, error) {
	if len(rest) == 0 {
		return config.Options{}, fmt.Errorf("missing shell for \"init\" (usage: zshireki init zsh)")
	}
	if rest[0] == "-h" || rest[0] == "--help" {
		return config.Options{
			Action: config.ActionHelp,
			Limit:  config.DefaultLimit,
		}, nil
	}
	if rest[0] != "zsh" {
		return config.Options{}, fmt.Errorf("unsupported shell %q for \"init\" (only \"zsh\" is supported)", rest[0])
	}
	if len(rest) > 1 {
		return config.Options{}, fmt.Errorf("unexpected arguments for \"init zsh\": %s", strings.Join(rest[1:], " "))
	}
	return config.Options{
		Action: config.ActionInitZsh,
		Limit:  config.DefaultLimit,
	}, nil
}

func parseSetupArgs(rest []string, stderr io.Writer) (config.Options, error) {
	fs := pflag.NewFlagSet("zshireki setup", pflag.ContinueOnError)
	if stderr == nil {
		fs.SetOutput(io.Discard)
	} else {
		fs.SetOutput(stderr)
	}

	pluginPath := fs.String("plugin", "", "explicit path to static Zsh widget script")
	zshrcPath := fs.String("zshrc", "", "explicit path to target .zshrc")
	// Accepted and ignored: the 2.0.0 install.sh passes --add-path, and setup no
	// longer writes PATH lines (installers place the binary on PATH instead).
	fs.Bool("add-path", false, "deprecated no-op")
	if err := fs.MarkHidden("add-path"); err != nil {
		return config.Options{}, err
	}
	// Hidden alias kept for the 2.0.0 npm preuninstall hook: .zshrc cleanup only.
	uninstall := fs.Bool("uninstall", false, "remove zshireki configuration from .zshrc")
	if err := fs.MarkHidden("uninstall"); err != nil {
		return config.Options{}, err
	}
	dryRun := fs.Bool("dry-run", false, "preview changes without writing files")
	bestEffort := fs.Bool("best-effort", false, "exit 0 when manual action is required")
	quiet := fs.Bool("quiet", false, "suppress informational output")
	showHelp := fs.BoolP("help", "h", false, "print help message and exit")

	if err := fs.Parse(rest); err != nil {
		return config.Options{}, err
	}
	if *showHelp {
		return config.Options{
			Action: config.ActionHelp,
			Limit:  config.DefaultLimit,
		}, nil
	}
	if len(fs.Args()) > 0 {
		return config.Options{}, fmt.Errorf("unexpected arguments for \"setup\": %s", strings.Join(fs.Args(), " "))
	}
	if fs.Changed("plugin") && *pluginPath == "" {
		return config.Options{}, fmt.Errorf("--plugin must not be empty")
	}
	if fs.Changed("zshrc") && *zshrcPath == "" {
		return config.Options{}, fmt.Errorf("--zshrc must not be empty")
	}

	return config.Options{
		Action: config.ActionSetup,
		Limit:  config.DefaultLimit,
		Setup: &config.SetupOptions{
			PluginPath: *pluginPath,
			ZshrcPath:  *zshrcPath,
			Uninstall:  *uninstall,
			DryRun:     *dryRun,
			BestEffort: *bestEffort,
			Quiet:      *quiet,
		},
	}, nil
}

func parseUninstallSelfArgs(rest []string, stderr io.Writer) (config.Options, error) {
	fs := pflag.NewFlagSet("zshireki uninstall-self", pflag.ContinueOnError)
	if stderr == nil {
		fs.SetOutput(io.Discard)
	} else {
		fs.SetOutput(stderr)
	}
	zshrcPath := fs.String("zshrc", "", "explicit path to target .zshrc")
	dryRun := fs.Bool("dry-run", false, "preview removals without changing anything")
	bestEffort := fs.Bool("best-effort", false, "exit 0 when manual action is required")
	quiet := fs.Bool("quiet", false, "suppress informational output")
	showHelp := fs.BoolP("help", "h", false, "print help message and exit")
	if err := fs.Parse(rest); err != nil {
		return config.Options{}, err
	}
	if *showHelp {
		return config.Options{Action: config.ActionHelp, Limit: config.DefaultLimit}, nil
	}
	if len(fs.Args()) > 0 {
		return config.Options{}, fmt.Errorf("unexpected arguments for \"uninstall-self\": %s", strings.Join(fs.Args(), " "))
	}
	if fs.Changed("zshrc") && *zshrcPath == "" {
		return config.Options{}, fmt.Errorf("--zshrc must not be empty")
	}
	return config.Options{
		Action: config.ActionUninstallSelf,
		Limit:  config.DefaultLimit,
		Setup: &config.SetupOptions{
			ZshrcPath:  *zshrcPath,
			DryRun:     *dryRun,
			BestEffort: *bestEffort,
			Quiet:      *quiet,
		},
	}, nil
}

// setupEnvOptions builds the setup options shared by setup and uninstall-self
// from the process environment.
func setupEnvOptions(opts *config.SetupOptions) *setup.Options {
	pathEnv := os.Getenv("PATH")
	argv0 := ""
	if len(os.Args) > 0 {
		argv0 = os.Args[0]
	}
	return &setup.Options{
		HomeDir:          os.Getenv("HOME"),
		Zdotdir:          os.Getenv("ZDOTDIR"),
		XDGConfigHome:    os.Getenv("XDG_CONFIG_HOME"),
		XDGDataHome:      os.Getenv("XDG_DATA_HOME"),
		ZshCustom:        os.Getenv("ZSH_CUSTOM"),
		AntigenDir:       os.Getenv("ADOTDIR"),
		HomebrewPrefixes: setup.DefaultHomebrewPrefixes(),
		PluginPath:       opts.PluginPath,
		ZshrcPath:        opts.ZshrcPath,
		ExecutablePath:   setup.ResolveInvokedExecutable(argv0, pathEnv),
		PathEnv:          pathEnv,
		Uninstall:        opts.Uninstall,
		DryRun:           opts.DryRun,
		BestEffort:       opts.BestEffort,
		Quiet:            opts.Quiet,
	}
}

func executeUninstallSelf(opts *config.SetupOptions, streams tty.IOStreams) int {
	if opts == nil {
		opts = &config.SetupOptions{}
	}
	res, err := setup.UninstallSelf(setupEnvOptions(opts))
	if err != nil {
		fmt.Fprintf(streams.Stderr, "zshireki uninstall-self: %v\n", err)
		return config.ExitError
	}
	prefix := "zshireki uninstall-self: "
	if opts.DryRun {
		prefix = "[dry-run] zshireki uninstall-self: "
	}
	if res.Action == setup.ActionManualRequired {
		fmt.Fprint(streams.Stderr, res.Guidance)
		if opts.BestEffort {
			return config.ExitConfirm
		}
		return config.ExitManualAction
	}
	if opts.Quiet {
		return config.ExitConfirm
	}
	removedVerb, deletedVerb := "removed", "deleted"
	if opts.DryRun {
		removedVerb, deletedVerb = "would remove", "would delete"
	}
	if res.Action == setup.ActionSkipped {
		fmt.Fprintf(streams.Stdout, "%snothing to remove (%s)\n", prefix, res.Note)
	} else {
		fmt.Fprintf(streams.Stdout, "%s%s the zshireki configuration from %s\n", prefix, removedVerb, res.ZshrcPath)
	}
	if res.RemovedPluginEntry {
		fmt.Fprintf(streams.Stdout, "%s%s zshireki from plugins=(...)\n", prefix, removedVerb)
	}
	for _, p := range append(append([]string{}, res.Removed...), res.Deleted...) {
		fmt.Fprintf(streams.Stdout, "%s%s %s\n", prefix, deletedVerb, p)
	}
	for _, k := range append(append([]string{}, res.Kept...), res.KeptFiles...) {
		fmt.Fprintf(streams.Stdout, "%skept %s\n", prefix, k)
	}
	if res.PackageHint != "" {
		fmt.Fprintf(streams.Stdout, "%s%s installation: its files belong to the package manager; finish with:\n    %s\n",
			prefix, res.Layout, res.PackageHint)
	}
	if res.Action == setup.ActionRemoved && !opts.DryRun {
		fmt.Fprintf(streams.Stdout, "%srestart your shell (exec zsh) to apply\n", prefix)
	}
	return config.ExitConfirm
}

func executeSetup(opts *config.SetupOptions, streams tty.IOStreams) int {
	if opts == nil {
		opts = &config.SetupOptions{}
	}
	res, err := setup.Run(setupEnvOptions(opts))
	if err != nil {
		fmt.Fprintf(streams.Stderr, "zshireki setup: %v\n", err)
		return config.ExitError
	}
	return reportSetup(opts, &res, streams)
}

func reportSetup(opts *config.SetupOptions, res *setup.Result, streams tty.IOStreams) int {
	prefix := "zshireki setup: "
	if opts.DryRun {
		prefix = "[dry-run] zshireki setup: "
	}

	if res.Action == setup.ActionManualRequired {
		fmt.Fprint(streams.Stderr, res.Guidance)
		if opts.BestEffort {
			return config.ExitConfirm
		}
		return config.ExitManualAction
	}

	if opts.Quiet {
		return config.ExitConfirm
	}
	if res.Action == setup.ActionSkipped {
		fmt.Fprintf(streams.Stderr, "%sskipped (%s)\n", prefix, res.Note)
		return config.ExitConfirm
	}

	targetDesc := res.ZshrcPath
	if res.WasSymlink {
		targetDesc = fmt.Sprintf("%s -> %s", res.ZshrcPath, res.ResolvedTarget)
	}
	how := map[setup.Manager]string{
		setup.ManagerOhMyZsh: "Oh My Zsh plugin: plugins entry + custom plugin link",
		setup.ManagerZinit:   "zinit light-mode",
		setup.ManagerAntigen: "antigen bundle",
		setup.ManagerDirect:  "source",
	}[res.Manager]
	if how == "" {
		how = "source"
	}
	action := res.Action
	if action == setup.ActionAlreadyConfigured {
		action = "already configured"
	}
	fmt.Fprintf(streams.Stdout, "%s%s in %s (%s)\n", prefix, action, targetDesc, how)
	if res.Note != "" && res.Action != setup.ActionAlreadyConfigured {
		fmt.Fprintf(streams.Stdout, "%snote: %s\n", prefix, res.Note)
	}
	if res.PathDir != "" {
		fmt.Fprintf(streams.Stdout, "%skept the PATH line for %s (2.0.0 installer layout)\n", prefix, res.PathDir)
	}
	if res.RemovedPluginEntry {
		fmt.Fprintf(streams.Stdout, "%sremoved zshireki from plugins=(...) in %s\n", prefix, res.ResolvedTarget)
	}
	for _, dir := range res.Removed {
		fmt.Fprintf(streams.Stdout, "%sremoved leftover %s\n", prefix, dir)
	}
	for _, dir := range res.Kept {
		fmt.Fprintf(streams.Stdout, "%skept %s (holds files setup did not create; remove it if unused)\n", prefix, dir)
	}
	for _, ch := range res.LegacyChanges {
		reportLegacyChange(streams, prefix, res.ResolvedTarget, res.Manager, ch)
	}
	if len(res.LegacyHints) > 0 {
		fmt.Fprintf(streams.Stdout, "%szsh-history-enquirer leftovers found; clean them up with:\n", prefix)
		for _, hint := range res.LegacyHints {
			fmt.Fprintf(streams.Stdout, "    %s\n", hint)
		}
	}
	if !opts.DryRun && (res.Action == setup.ActionInstalled || res.Action == setup.ActionUpdated || res.Action == setup.ActionRemoved) {
		fmt.Fprintf(streams.Stdout, "%srestart your shell (exec zsh) to apply\n", prefix)
	}
	return config.ExitConfirm
}

func reportLegacyChange(streams tty.IOStreams, prefix, file string, manager setup.Manager, ch setup.LegacyChange) {
	where := fmt.Sprintf("%s:%d", file, ch.Line)
	if ch.EndLine > ch.Line {
		where = fmt.Sprintf("%s:%d-%d", file, ch.Line, ch.EndLine)
	}
	switch ch.Kind {
	case setup.LegacyKindPluginEntry:
		if manager == setup.ManagerOhMyZsh {
			fmt.Fprintf(streams.Stdout, "%sreplaced zsh-history-enquirer with zshireki in plugins=(...) at %s\n", prefix, where)
		} else {
			fmt.Fprintf(streams.Stdout, "%sremoved zsh-history-enquirer from plugins=(...) at %s\n", prefix, where)
		}
	case setup.LegacyKindForkedLoader:
		fmt.Fprintf(streams.Stdout, "%sreplaced subprocess loader at %s: %s\n", prefix, where, strings.TrimSpace(ch.Before))
	case setup.LegacyKindZinitEntry:
		fmt.Fprintf(streams.Stdout, "%sremoved the zthxxx/zsh-history-enquirer entry and its ices from the zinit for statement at %s\n", prefix, where)
	case setup.LegacyKindZinitStatement:
		fmt.Fprintf(streams.Stdout, "%scommented out the zinit for statement at %s (it only loaded zsh-history-enquirer)\n", prefix, where)
	case setup.LegacyKindHeredocLine:
		fmt.Fprintf(streams.Stdout, "%sremoved zthxxx/zsh-history-enquirer from the antigen bundles heredoc at %s\n", prefix, where)
	default:
		fmt.Fprintf(streams.Stdout, "%sdisabled legacy line at %s: %s\n", prefix, where, strings.TrimSpace(ch.Before))
	}
}

// Execute runs the zshireki CLI with the provided arguments and I/O streams,
// returning the process exit code.
func Execute(args []string, streams tty.IOStreams) int {
	if streams.Stdout == nil {
		streams.Stdout = io.Discard
	}
	if streams.Stderr == nil {
		streams.Stderr = io.Discard
	}

	opts, err := ParseArgs(args, streams.Stderr)
	if err != nil {
		fmt.Fprintf(streams.Stderr, "zshireki: %v\n", err)
		return config.ExitError
	}

	switch opts.Action {
	case config.ActionVersion:
		fmt.Fprintln(streams.Stdout, version.Get().String())
		return config.ExitConfirm
	case config.ActionHelp:
		fmt.Fprint(streams.Stdout, usageText)
		return config.ExitConfirm
	case config.ActionInitZsh:
		script := shell.ZshInitScript()
		if !strings.HasSuffix(script, "\n") {
			script += "\n"
		}
		fmt.Fprint(streams.Stdout, script)
		return config.ExitConfirm
	case config.ActionSetup:
		return executeSetup(opts.Setup, streams)
	case config.ActionUninstallSelf:
		return executeUninstallSelf(opts.Setup, streams)
	case config.ActionSearch:
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP)
		defer stop()
		return app.RunInteractive(ctx, opts, streams)
	default:
		fmt.Fprintf(streams.Stderr, "zshireki: unknown action %d\n", opts.Action)
		return config.ExitError
	}
}
