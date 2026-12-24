package database

import "embed"

// migrationFS carries the SQL migration files; mustEmbed pulls them out with
// a build-time guarantee instead of runtime surprises.
//
//go:embed migrations/*.sql
var migrationFS embed.FS
