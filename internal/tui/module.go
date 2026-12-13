package tui

import "go.uber.org/fx"

// Module provides tui.Runner to the Fx dependency graph.
var Module = fx.Module("tui", fx.Provide(NewRunner))
