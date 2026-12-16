package config

import "testing"

func TestConstantsAndActions(t *testing.T) {
	t.Parallel()

	if DefaultLimit != 15 {
		t.Fatalf("DefaultLimit = %d, want 15", DefaultLimit)
	}
	if ExitConfirm != 0 || ExitCancel != 1 || ExitError != 2 {
		t.Fatalf("exit codes = (%d, %d, %d), want (0, 1, 2)", ExitConfirm, ExitCancel, ExitError)
	}

	actions := map[Action]string{
		ActionSearch:  "search",
		ActionInitZsh: "init-zsh",
		ActionSetup:   "setup",
		ActionVersion: "version",
		ActionHelp:    "help",
	}
	if len(actions) != 5 {
		t.Fatalf("expected 5 distinct Action values, got %d", len(actions))
	}
}
