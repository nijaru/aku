package aku

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"github.com/nijaru/aku/internal/contract"
	openapiapi "github.com/nijaru/aku/openapi"
)

// Route represents a registered route and its metadata.
type Route struct {
	Method         string
	Pattern        string
	Status         int
	Summary        string
	Description    string
	OperationID    string
	Deprecated     bool
	Internal       bool
	Tags           []string
	Security       []map[string][]string
	Schema         *RequestSchema
	OutputType     reflect.Type
	response       contract.Response
	openapi        *openapiapi.Operation
	openapiPatches []openapiapi.OperationPatch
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
	clone.response.Fields = slices.Clone(route.response.Fields)
	clone.openapi = cloneOpenAPIOperation(route.openapi)
	clone.openapiPatches = cloneOpenAPIOperationPatches(route.openapiPatches)
	if route.Schema != nil {
		schema := *route.Schema
		schema.Parameters = slices.Clone(route.Schema.Parameters)
		schema.BodyMediaTypes = slices.Clone(route.Schema.BodyMediaTypes)
		schema.Auth = slices.Clone(route.Schema.Auth)
		clone.Schema = &schema
	}
	return &clone
}

func cloneOpenAPIOperationPatches(patches []openapiapi.OperationPatch) []openapiapi.OperationPatch {
	if patches == nil {
		return nil
	}
	clones := make([]openapiapi.OperationPatch, len(patches))
	for i, patch := range patches {
		clones[i] = cloneOpenAPIOperationPatch(patch)
	}
	return clones
}

func cloneOpenAPIOperationPatch(patch openapiapi.OperationPatch) openapiapi.OperationPatch {
	clone := patch
	clone.Tags = slices.Clone(patch.Tags)
	clone.Parameters = make([]openapiapi.Parameter, len(patch.Parameters))
	for i, parameter := range patch.Parameters {
		clone.Parameters[i] = parameter
		clone.Parameters[i].Schema = cloneOpenAPISchema(parameter.Schema)
	}
	if patch.Responses != nil {
		clone.Responses = make(map[string]openapiapi.Response, len(patch.Responses))
		for status, response := range patch.Responses {
			clone.Responses[status] = cloneOpenAPIResponse(response)
		}
	}
	return clone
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

func validateOpenAPIOperation(operation *openapiapi.Operation) error {
	if operation == nil {
		return nil
	}
	for i, parameter := range operation.Parameters {
		if err := validateOpenAPISchema(parameter.Schema); err != nil {
			return fmt.Errorf("OpenAPI parameter %d: %w", i, err)
		}
	}
	if operation.RequestBody != nil {
		for mediaType, content := range operation.RequestBody.Content {
			if err := validateOpenAPISchema(content.Schema); err != nil {
				return fmt.Errorf("OpenAPI request body %q: %w", mediaType, err)
			}
		}
	}
	for status, response := range operation.Responses {
		if err := validateOpenAPIResponse(response); err != nil {
			return fmt.Errorf("OpenAPI response %q: %w", status, err)
		}
	}
	return nil
}

func validateOpenAPIOperationPatch(patch openapiapi.OperationPatch) error {
	for i, parameter := range patch.Parameters {
		if err := validateOpenAPISchema(parameter.Schema); err != nil {
			return fmt.Errorf("OpenAPI patch parameter %d: %w", i, err)
		}
	}
	for status, response := range patch.Responses {
		if err := validateOpenAPIResponse(response); err != nil {
			return fmt.Errorf("OpenAPI patch response %q: %w", status, err)
		}
	}
	return nil
}

func validateOpenAPIResponse(response openapiapi.Response) error {
	for mediaType, content := range response.Content {
		if err := validateOpenAPISchema(content.Schema); err != nil {
			return fmt.Errorf("content %q: %w", mediaType, err)
		}
	}
	for name, header := range response.Headers {
		if err := validateOpenAPISchema(header.Schema); err != nil {
			return fmt.Errorf("header %q: %w", name, err)
		}
	}
	return nil
}

func validateOpenAPISchema(schema openapiapi.Schema) error {
	return validateOpenAPISchemaActive(schema, make(map[*openapiapi.Schema]bool))
}

func validateOpenAPISchemaActive(
	schema openapiapi.Schema,
	active map[*openapiapi.Schema]bool,
) error {
	if schema.Example != nil {
		if _, err := json.Marshal(schema.Example); err != nil {
			return fmt.Errorf("example is not JSON-compatible: %w", err)
		}
	}
	for i, value := range schema.Enum {
		if _, err := json.Marshal(value); err != nil {
			return fmt.Errorf("enum value %d is not JSON-compatible: %w", i, err)
		}
	}
	for _, property := range schema.Properties {
		if err := validateOpenAPISchemaActive(property, active); err != nil {
			return err
		}
	}
	if schema.AdditionalProperties != nil {
		if active[schema.AdditionalProperties] {
			return fmt.Errorf("recursive schema")
		}
		active[schema.AdditionalProperties] = true
		err := validateOpenAPISchemaActive(*schema.AdditionalProperties, active)
		delete(active, schema.AdditionalProperties)
		if err != nil {
			return err
		}
	}
	if schema.Items != nil {
		if active[schema.Items] {
			return fmt.Errorf("recursive schema")
		}
		active[schema.Items] = true
		err := validateOpenAPISchemaActive(*schema.Items, active)
		delete(active, schema.Items)
		if err != nil {
			return err
		}
	}
	return nil
}

func cloneOpenAPISchema(schema openapiapi.Schema) openapiapi.Schema {
	return cloneOpenAPISchemaActive(schema, make(map[*openapiapi.Schema]bool))
}

func cloneOpenAPISchemaActive(
	schema openapiapi.Schema,
	active map[*openapiapi.Schema]bool,
) openapiapi.Schema {
	clone := schema
	clone.Required = slices.Clone(schema.Required)
	if schema.Enum != nil {
		clone.Enum = make([]any, len(schema.Enum))
		for i, value := range schema.Enum {
			clone.Enum[i] = cloneOpenAPIExample(value)
		}
	}
	clone.Example = cloneOpenAPIExample(schema.Example)
	if schema.Properties != nil {
		clone.Properties = make(map[string]openapiapi.Schema, len(schema.Properties))
		for name, property := range schema.Properties {
			clone.Properties[name] = cloneOpenAPISchemaActive(property, active)
		}
	}
	if schema.AdditionalProperties != nil {
		if active[schema.AdditionalProperties] {
			clone.AdditionalProperties = &openapiapi.Schema{}
		} else {
			active[schema.AdditionalProperties] = true
			additional := cloneOpenAPISchemaActive(*schema.AdditionalProperties, active)
			delete(active, schema.AdditionalProperties)
			clone.AdditionalProperties = &additional
		}
	}
	if schema.Items != nil {
		if active[schema.Items] {
			clone.Items = &openapiapi.Schema{}
		} else {
			active[schema.Items] = true
			items := cloneOpenAPISchemaActive(*schema.Items, active)
			delete(active, schema.Items)
			clone.Items = &items
		}
	}
	return clone
}

func cloneOpenAPIExample(example any) any {
	if example == nil {
		return nil
	}
	data, err := json.Marshal(example)
	if err != nil {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var clone any
	if err := decoder.Decode(&clone); err != nil {
		return nil
	}
	return clone
}

func (m routeMeta) route(method, pattern string, schema *RequestSchema, response contract.Response) *Route {
	security := m.security
	if len(security) == 0 && schema != nil {
		required := make(map[string][]string)
		for _, auth := range schema.Auth {
			if auth.Required {
				required[auth.Name] = []string{}
			}
		}
		// A single requirement object means all credentials are required.
		if len(required) > 0 {
			security = []map[string][]string{required}
		}
	}
	return &Route{
		Method: method, Pattern: pattern, Status: response.Status,
		Summary: m.summary, Description: m.description, OperationID: m.operationID,
		Deprecated: m.deprecated, Internal: m.internal, Tags: m.tags, Security: security,
		Schema: schema, OutputType: response.OutputType, response: response,
		openapi: m.openapi, openapiPatches: m.openapiPatches,
	}
}

// operation projects a detached route snapshot into the OpenAPI generator.
func (r *Route) operation() *contract.Operation {
	return &contract.Operation{
		Method: r.Method, Pattern: r.Pattern, Status: r.Status,
		Summary: r.Summary, Description: r.Description, OperationID: r.OperationID,
		Deprecated: r.Deprecated, Internal: r.Internal, Tags: r.Tags, Security: r.Security,
		Request: r.Schema, Response: r.response,
	}
}
