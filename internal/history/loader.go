package history

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"go.uber.org/fx"
)

const defaultHistoryFilename = ".zsh_history"

type fileLoader struct{}

// NewFileLoader returns a Loader that reads and parses Zsh history files from disk.
func NewFileLoader() Loader {
	return fileLoader{}
}

// ResolvePath selects the history file path using priority:
// override -> $HISTFILE -> ~/.zsh_history.
func ResolvePath(override string) string {
	return resolvePath(override, os.Getenv, os.UserHomeDir)
}

func resolvePath(override string, getenv func(string) string, userHomeDir func() (string, error)) string {
	if override != "" {
		return override
	}
	if histFile := getenv("HISTFILE"); histFile != "" {
		return histFile
	}
	home, err := userHomeDir()
	if err != nil || home == "" {
		return defaultHistoryFilename
	}
	return filepath.Join(home, defaultHistoryFilename)
}

func (fileLoader) Load(path string) ([]Entry, error) {
	// path is intentionally caller-provided (resolved from --history-file,
	// $HISTFILE, or ~/.zsh_history).
	data, err := os.ReadFile(path) //nolint:gosec // history file path is an explicit user-configured input
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read history file %q: %w", path, err)
	}
	return Parse(data), nil
}

// Module provides history.Loader to the Fx dependency graph.
var Module = fx.Module("history", fx.Provide(NewFileLoader))
