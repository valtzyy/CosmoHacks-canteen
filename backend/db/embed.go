// Package dbfiles embeds the SQL migrations into the API binary so the server
// can migrate its own database at startup.
package dbfiles

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS
