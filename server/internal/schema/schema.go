// Package schema has the tables of the database.
package schema

import _ "embed"

//go:embed schema.sql
var SQL string
