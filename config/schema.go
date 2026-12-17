package config

import _ "embed"

// Schema is the version 1 project configuration JSON Schema.
//
//go:embed schema.json
var Schema string
