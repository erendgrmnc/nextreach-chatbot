// Package migrations embeds the goose SQL files so the binary is
// self-migrating (plan §2 decisions).
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
