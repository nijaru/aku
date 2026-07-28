package openapi

import "slices"

// OperationPatch contains additive OpenAPI metadata for a generated operation.
// It is intentionally narrower than Operation so it cannot replace runtime
// route metadata by accident.
type OperationPatch struct {
	Tags       []string
	Parameters []Parameter
	Responses  map[string]Response
}

// ApplyOperationPatch adds documentation metadata to an operation. A patch
// may add responses or enrich an existing response with content and headers.
func ApplyOperationPatch(operation *Operation, patch OperationPatch) {
	if operation == nil {
		return
	}
	operation.Tags = append(operation.Tags, patch.Tags...)
	operation.Parameters = append(operation.Parameters, patch.Parameters...)
	if len(patch.Responses) == 0 {
		return
	}
	if operation.Responses == nil {
		operation.Responses = make(map[string]Response, len(patch.Responses))
	}
	for status, response := range patch.Responses {
		current, exists := operation.Responses[status]
		if !exists {
			operation.Responses[status] = cloneResponse(response)
			continue
		}
		if response.Description != "" {
			current.Description = response.Description
		}
		if len(response.Content) > 0 {
			if current.Content == nil {
				current.Content = make(map[string]MediaType, len(response.Content))
			}
			for mediaType, content := range response.Content {
				current.Content[mediaType] = MediaType{Schema: cloneSchema(content.Schema)}
			}
		}
		if len(response.Headers) > 0 {
			if current.Headers == nil {
				current.Headers = make(map[string]Header, len(response.Headers))
			}
			for name, header := range response.Headers {
				current.Headers[name] = Header{
					Description: header.Description,
					Schema:      cloneSchema(header.Schema),
				}
			}
		}
		operation.Responses[status] = current
	}
}

func cloneSchema(schema Schema) Schema {
	clone := schema
	clone.Required = slices.Clone(schema.Required)
	clone.Enum = slices.Clone(schema.Enum)
	if schema.Properties != nil {
		clone.Properties = make(map[string]Schema, len(schema.Properties))
		for name, property := range schema.Properties {
			clone.Properties[name] = cloneSchema(property)
		}
	}
	if schema.AdditionalProperties != nil {
		additional := cloneSchema(*schema.AdditionalProperties)
		clone.AdditionalProperties = &additional
	}
	if schema.Items != nil {
		items := cloneSchema(*schema.Items)
		clone.Items = &items
	}
	return clone
}

func cloneResponse(response Response) Response {
	clone := response
	if response.Content != nil {
		clone.Content = make(map[string]MediaType, len(response.Content))
		for mediaType, content := range response.Content {
			clone.Content[mediaType] = MediaType{Schema: cloneSchema(content.Schema)}
		}
	}
	if response.Headers != nil {
		clone.Headers = make(map[string]Header, len(response.Headers))
		for name, header := range response.Headers {
			clone.Headers[name] = Header{
				Description: header.Description,
				Schema:      cloneSchema(header.Schema),
			}
		}
	}
	return clone
}
