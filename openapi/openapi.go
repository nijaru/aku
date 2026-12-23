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
