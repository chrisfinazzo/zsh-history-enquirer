package app

import "go.uber.org/fx"

// Module provides *app.App to the Fx dependency graph.
var Module = fx.Module("app", fx.Provide(New))
