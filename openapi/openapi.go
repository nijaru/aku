// Package openapi exposes Aku's generated OpenAPI document model.
package openapi

import internal "github.com/nijaru/aku/internal/openapi"

type (
	Document       = internal.Document
	Info           = internal.Info
	Components     = internal.Components
	SecurityScheme = internal.SecurityScheme
	PathItem       = internal.PathItem
	Operation      = internal.Operation
	Parameter      = internal.Parameter
	RequestBody    = internal.RequestBody
	Response       = internal.Response
	Header         = internal.Header
	MediaType      = internal.MediaType
	Schema         = internal.Schema
	Route          = internal.Route
)

// OperationPatch contains additive documentation metadata for a generated
// operation. It does not change runtime dispatch or serialization.
type OperationPatch = internal.OperationPatch

// Generate builds an OpenAPI document from standalone route metadata and
// security schemes.
//
// Deprecated: use aku.App.OpenAPIDocument for the authoritative application
// projection. This lower-level adapter cannot see compiled response plans or
// route-level OpenAPI patches.
func Generate(
	title, version string,
	routes []Route,
	securitySchemes map[string]SecurityScheme,
) *Document {
	return internal.Generate(title, version, routes, securitySchemes)
}
