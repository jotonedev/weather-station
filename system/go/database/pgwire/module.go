package pgwire

import "go.uber.org/fx"

// Module provides the optional read-only PostgreSQL wire server.
var Module = fx.Module("pgwire",
	fx.Provide(
		NewConfig,
	),
	fx.Invoke(NewServer),
)
