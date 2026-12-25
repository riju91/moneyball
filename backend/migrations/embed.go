// Package migrations embeds the SQL migration files.
package migrations

import "embed"

// FS holds all *.up.sql migrations.
//
//go:embed *.up.sql
var FS embed.FS
