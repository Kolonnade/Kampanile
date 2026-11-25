package push

import _ "embed"

// Schema is a reference migration for storing subscriptions (schema.sql).
//
//go:embed schema.sql
var Schema string
