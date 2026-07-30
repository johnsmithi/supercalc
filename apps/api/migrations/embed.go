// Package migrations embeds the SQL migration files.
//
// The embed declaration lives here rather than in internal/infra/migrate
// because //go:embed cannot reference paths outside its own package directory —
// no "..".
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
