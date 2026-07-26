package aku

import (
	"net/http"
	"reflect"
	"slices"

	"github.com/nijaru/aku/internal/contract"
	openapiapi "github.com/nijaru/aku/openapi"
)

// Route represents a registered route and its metadata.
type Route struct {
	Method      string
	Pattern     string
	Status      int
	Summary     string
	Description string
	OperationID string
	Deprecated  bool
	Internal    bool
	Tags        []string
	Security    []map[string][]string
	Schema      *RequestSchema
	OutputType  reflect.Type
	middleware  []func(http.Handler) http.Handler
	operation   *contract.Operation
	openapi     *openapiapi.Operation
}

func (r *Route) GetMethod() string      { return r.Method }
func (r *Route) GetPattern() string     { return r.Pattern }
func (r *Route) GetStatus() int         { return r.Status }
func (r *Route) GetSummary() string     { return r.Summary }
func (r *Route) GetDescription() string { return r.Description }
func (r *Route) GetOperationID() string { return r.OperationID }
func (r *Route) GetDeprecated() bool    { return r.Deprecated }
func (r *Route) GetInternal() bool      { return r.Internal }
func (r *Route) GetTags() []string      { return slices.Clone(r.Tags) }
func (r *Route) GetSecurity() []map[string][]string {
	return cloneSecurity(r.Security)
}
func (r *Route) GetSchema() *RequestSchema   { return r.Schema }
func (r *Route) GetOutputType() reflect.Type { return r.OutputType }

func cloneSecurity(security []map[string][]string) []map[string][]string {
	if security == nil {
		return nil
	}
	clone := make([]map[string][]string, len(security))
	for i, requirement := range security {
		clone[i] = make(map[string][]string, len(requirement))
		for name, scopes := range requirement {
			clone[i][name] = slices.Clone(scopes)
		}
	}
	return clone
}

func cloneRoute(route *Route) *Route {
	if route == nil {
		return nil
	}
	clone := *route
	clone.Tags = slices.Clone(route.Tags)
	clone.Security = cloneSecurity(route.Security)
	clone.middleware = slices.Clone(route.middleware)
	clone.operation = cloneOperation(route.operation)
	clone.openapi = cloneOpenAPIOperation(route.openapi)
	if route.Schema != nil {
		schema := *route.Schema
		schema.Parameters = slices.Clone(route.Schema.Parameters)
		schema.Auth = slices.Clone(route.Schema.Auth)
		clone.Schema = &schema
	}
	return &clone
}

func cloneOpenAPIOperation(operation *openapiapi.Operation) *openapiapi.Operation {
	if operation == nil {
		return nil
	}
	clone := *operation
	clone.Tags = slices.Clone(operation.Tags)
	clone.Parameters = make([]openapiapi.Parameter, len(operation.Parameters))
	for i, parameter := range operation.Parameters {
		clone.Parameters[i] = parameter
		clone.Parameters[i].Schema = cloneOpenAPISchema(parameter.Schema)
	}
	clone.Security = cloneSecurity(operation.Security)
	clone.RequestBody = cloneOpenAPIRequestBody(operation.RequestBody)
	if operation.Responses != nil {
		clone.Responses = make(map[string]openapiapi.Response, len(operation.Responses))
		for status, response := range operation.Responses {
			clone.Responses[status] = cloneOpenAPIResponse(response)
		}
	}
	return &clone
}

func cloneOpenAPIRequestBody(body *openapiapi.RequestBody) *openapiapi.RequestBody {
	if body == nil {
		return nil
	}
	clone := *body
	if body.Content != nil {
		clone.Content = make(map[string]openapiapi.MediaType, len(body.Content))
		for mediaType, content := range body.Content {
			content.Schema = cloneOpenAPISchema(content.Schema)
			clone.Content[mediaType] = content
		}
	}
	return &clone
}

func cloneOpenAPIResponse(response openapiapi.Response) openapiapi.Response {
	clone := response
	if response.Content != nil {
		clone.Content = make(map[string]openapiapi.MediaType, len(response.Content))
		for mediaType, content := range response.Content {
			content.Schema = cloneOpenAPISchema(content.Schema)
			clone.Content[mediaType] = content
		}
	}
	if response.Headers != nil {
		clone.Headers = make(map[string]openapiapi.Header, len(response.Headers))
		for name, header := range response.Headers {
			header.Schema = cloneOpenAPISchema(header.Schema)
			clone.Headers[name] = header
		}
	}
	return clone
}

func cloneOpenAPISchema(schema openapiapi.Schema) openapiapi.Schema {
	clone := schema
	clone.Required = slices.Clone(schema.Required)
	clone.Enum = slices.Clone(schema.Enum)
	if schema.Properties != nil {
		clone.Properties = make(map[string]openapiapi.Schema, len(schema.Properties))
		for name, property := range schema.Properties {
			clone.Properties[name] = cloneOpenAPISchema(property)
		}
	}
	if schema.AdditionalProperties != nil {
		additional := cloneOpenAPISchema(*schema.AdditionalProperties)
		clone.AdditionalProperties = &additional
	}
	if schema.Items != nil {
		items := cloneOpenAPISchema(*schema.Items)
		clone.Items = &items
	}
	return clone
}

func cloneOperation(operation *contract.Operation) *contract.Operation {
	if operation == nil {
		return nil
	}
	clone := *operation
	clone.Tags = slices.Clone(operation.Tags)
	clone.Security = cloneSecurity(operation.Security)
	if operation.Request != nil {
		request := *operation.Request
		request.Parameters = slices.Clone(operation.Request.Parameters)
		request.Auth = slices.Clone(operation.Request.Auth)
		clone.Request = &request
	}
	clone.Response.Fields = slices.Clone(operation.Response.Fields)
	return &clone
}
