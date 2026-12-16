// Package migrations embeds the goose SQL files so the app can migrate on startup.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
