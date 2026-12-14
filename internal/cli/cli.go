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
	"github.com/zthxxx/zshireki/internal/shell"
	"github.com/zthxxx/zshireki/internal/tty"
	"github.com/zthxxx/zshireki/internal/version"
)

const usageText = `zshireki — lightweight inline Zsh history search widget

Usage:
  zshireki [flags] [-- <query>]
  zshireki init zsh

Commands:
  init zsh    Print Zsh ZLE widget initialization script

Flags:
  -f, --history-file <path>   Path to Zsh history file (default $HISTFILE or ~/.zsh_history)
  -n, --limit <int>           Maximum visible candidate rows (default 15, env ZSHIREKI_LIMIT)
      --alt-screen            Render in terminal alternate screen buffer (env ZSHIREKI_ALT_SCREEN=1)
      --no-color              Disable all ANSI SGR styling
      --debug                 Enable diagnostic logging to stderr
  -v, --version               Print version information and exit
  -h, --help                  Print this help message and exit

Environment:
  HISTFILE             Default history file path when --history-file is omitted
  ZSHIREKI_LIMIT       Default maximum visible candidate rows when --limit is omitted
  ZSHIREKI_ALT_SCREEN  When set to 1, renders in terminal alternate screen buffer
  NO_COLOR             When set and non-empty, disables all ANSI SGR output
  ZSHIREKI_DEBUG       When set to 1, enables diagnostic logging to stderr
`

// Main executes zshireki using process arguments and standard I/O streams,
// returning the process exit code.
func Main() int {
	return Execute(os.Args[1:], tty.DefaultIOStreams())
}

// ParseArgs parses CLI arguments and relevant environment variables into
// resolved runtime Options. Subcommand routing ("init zsh") is only evaluated
// when args[0] is literally "init" prior to any "--" option terminator.
func ParseArgs(args []string, stderr io.Writer) (config.Options, error) {
	if len(args) > 0 && args[0] == "init" {
		return parseInitArgs(args[1:])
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

	promptSetVal, hasPromptSet := os.LookupEnv("ZSHIREKI_PROMPT_SET")
	promptSet := hasPromptSet && promptSetVal != "" && promptSetVal != "0"

	return config.Options{
		Action:              config.ActionSearch,
		Query:               query,
		HistoryFile:         *historyFile,
		HistoryFileExplicit: historyFileExplicit,
		Limit:               resolvedLimit,
		NoColor:             *noColor || os.Getenv("NO_COLOR") != "",
		AltScreen:           *altScreen || os.Getenv("ZSHIREKI_ALT_SCREEN") == "1",
		Debug:               *debug || os.Getenv("ZSHIREKI_DEBUG") == "1",
		PromptPrefix:        os.Getenv("ZSHIREKI_PROMPT"),
		PromptSet:           promptSet,
	}, nil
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
	case config.ActionSearch:
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP)
		defer stop()
		return app.RunInteractive(ctx, opts, streams)
	default:
		fmt.Fprintf(streams.Stderr, "zshireki: unknown action %d\n", opts.Action)
		return config.ExitError
	}
}
