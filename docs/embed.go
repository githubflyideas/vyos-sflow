// Package docs embeds the product's operator manual and API description.
package docs

import "embed"

// FS contains the manual served by the authenticated API.
//
//go:embed MANUAL.md MANUAL.zh-TW.md
var FS embed.FS

// OpenAPIJSON is the API description served at /api/v1/openapi.json.
//
//go:embed openapi.json
var OpenAPIJSON []byte
