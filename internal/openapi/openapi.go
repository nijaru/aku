package openapi

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nijaru/aku/internal/bind"
	"github.com/nijaru/aku/internal/contract"
)

// Document represents an OpenAPI 3.0.3 document.
type Document struct {
	OpenAPI    string              `json:"openapi"`
	Info       Info                `json:"info"`
	Paths      map[string]PathItem `json:"paths"`
	Components *Components         `json:"components,omitempty"`
}

type Info struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version"`
}

type Components struct {
	Schemas         map[string]Schema         `json:"schemas,omitempty"`
	SecuritySchemes map[string]SecurityScheme `json:"securitySchemes,omitempty"`
}

type SecurityScheme struct {
	Type             string `json:"type"` // "apiKey", "http", "oauth2", "openIdConnect"
	Description      string `json:"description,omitempty"`
	Name             string `json:"name,omitempty"`             // for apiKey
	In               string `json:"in,omitempty"`               // for apiKey: "query", "header", "cookie"
	Scheme           string `json:"scheme,omitempty"`           // for http
	BearerFormat     string `json:"bearerFormat,omitempty"`     // for http ("bearer")
	OpenIdConnectUrl string `json:"openIdConnectUrl,omitempty"` // for openIdConnect
}

type PathItem map[string]*Operation

type Operation struct {
	Summary     string                `json:"summary,omitempty"`
	Description string                `json:"description,omitempty"`
	OperationID string                `json:"operationId,omitempty"`
	Deprecated  bool                  `json:"deprecated,omitempty"`
	Tags        []string              `json:"tags,omitempty"`
	Parameters  []Parameter           `json:"parameters,omitempty"`
	RequestBody *RequestBody          `json:"requestBody,omitempty"`
	Responses   map[string]Response   `json:"responses"`
	Security    []map[string][]string `json:"security,omitempty"`
}

type Parameter struct {
	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
	Schema   Schema `json:"schema"`
}

type RequestBody struct {
	Content  map[string]MediaType `json:"content"`
	Required bool                 `json:"required,omitempty"`
}

type Response struct {
	Description string               `json:"description"`
	Content     map[string]MediaType `json:"content,omitempty"`
	Headers     map[string]Header    `json:"headers,omitempty"`
}

type Header struct {
	Description string `json:"description,omitempty"`
	Schema      Schema `json:"schema"`
}

type MediaType struct {
	Schema Schema `json:"schema"`
}

type Schema struct {
	Ref                  string            `json:"$ref,omitempty"`
	Type                 string            `json:"type,omitempty"`
	Format               string            `json:"format,omitempty"`
	Properties           map[string]Schema `json:"properties,omitempty"`
	AdditionalProperties *Schema           `json:"additionalProperties,omitempty"`
	Items                *Schema           `json:"items,omitempty"`
	Required             []string          `json:"required,omitempty"`
	Minimum              *float64          `json:"minimum,omitempty"`
	Maximum              *float64          `json:"maximum,omitempty"`
	MinLength            *int              `json:"minLength,omitempty"`
	MaxLength            *int              `json:"maxLength,omitempty"`
	MinItems             *int              `json:"minItems,omitempty"`
	MaxItems             *int              `json:"maxItems,omitempty"`
	Pattern              string            `json:"pattern,omitempty"`
	Enum                 []any             `json:"enum,omitempty"`
	Example              any               `json:"example,omitempty"`
}

// JSON returns the JSON representation of the document.
func (d *Document) JSON() ([]byte, error) {
	return json.MarshalIndent(d, "", "  ")
}

// Route is the interface required by the generator.
// This decouples the generator from the main aku package if needed,
// though we usually pass aku.Route.
type Route interface {
	GetMethod() string
	GetPattern() string
	GetStatus() int
	GetSummary() string
	GetDescription() string
	GetOperationID() string
	GetDeprecated() bool
	GetInternal() bool
	GetTags() []string
	GetSchema() *bind.Schema
	GetOutputType() reflect.Type
	GetSecurity() []map[string][]string
}

// Generate builds an OpenAPI document from a list of routes and global security schemes.
func Generate(
	title, version string,
	routes []Route,
	securitySchemes map[string]SecurityScheme,
) *Document {
	g := &generator{
		doc: &Document{
			OpenAPI: "3.0.3",
			Info: Info{
				Title:   title,
				Version: version,
			},
			Paths: make(map[string]PathItem),
			Components: &Components{
				Schemas:         make(map[string]Schema),
				SecuritySchemes: securitySchemes,
			},
		},
	}

	for _, r := range routes {
		if r.GetInternal() {
			continue
		}

		pattern := r.GetPattern()
		if _, ok := g.doc.Paths[pattern]; !ok {
			g.doc.Paths[pattern] = make(PathItem)
		}

		op := &Operation{
			Summary:     r.GetSummary(),
			Description: r.GetDescription(),
			OperationID: r.GetOperationID(),
			Deprecated:  r.GetDeprecated(),
			Tags:        r.GetTags(),
			Responses:   make(map[string]Response),
			Security:    r.GetSecurity(),
		}

		// Parameters (path, query, header) and request bodies.
		schema := r.GetSchema()
		if schema != nil {
			for _, p := range schema.Parameters {
				if p.In == "form" || p.In == "context" {
					continue // form handled below, context is internal
				}
				ps := g.reflectToSchema(p.Type)
				g.applyValidation(&ps, p.Validate)
				if p.Example != "" {
					ps.Example = p.Example
				}
				required := p.Required
				if p.In == "path" {
					required = true
				}
				op.Parameters = append(op.Parameters, Parameter{
					Name:     p.Name,
					In:       p.In,
					Required: required,
					Schema:   ps,
				})
			}

			// Request Body (JSON or Form)
			if schema.Body != nil {
				op.RequestBody = g.requestBody(
					schema.Body,
					schema.BodyMediaTypes,
					schema.BodyRequired,
				)
			}

			// Collect Form parameters into a multipart/form-data body
			formProps := make(map[string]Schema)
			var formRequired []string
			for _, p := range schema.Parameters {
				if p.In == "form" {
					ps := g.reflectToSchema(p.Type)
					g.applyValidation(&ps, p.Validate)
					formProps[p.Name] = ps
					if p.Required {
						formRequired = append(formRequired, p.Name)
					}
				}
			}
			if len(formProps) > 0 {
				if op.RequestBody == nil {
					op.RequestBody = &RequestBody{Content: make(map[string]MediaType)}
				}
				op.RequestBody.Content["multipart/form-data"] = MediaType{
					Schema: Schema{
						Type:       "object",
						Properties: formProps,
						Required:   formRequired,
					},
				}
			}
		}

		// Success Response
		status := r.GetStatus()
		if status == 0 {
			status = 200
		}

		statusStr := fmt.Sprintf("%d", status)
		res := Response{Description: "Success"}

		outputType := r.GetOutputType()
		if status != 204 && outputType != nil {
			mediaType := "application/json"
			outSchema := g.reflectToSchema(outputType)

			// Detect streaming types
			baseOutputType := outputType
			for baseOutputType.Kind() == reflect.Pointer {
				baseOutputType = baseOutputType.Elem()
			}
			name := baseOutputType.Name()
			pkg := baseOutputType.PkgPath()
			if outputType.Implements(reflect.TypeFor[io.Reader]()) {
				mediaType = "application/octet-stream"
				outSchema = Schema{Type: "string", Format: "binary"}
			} else if name == "Stream" && (pkg == "github.com/nijaru/aku" || pkg == "aku") {
				mediaType = "*/*" // could be anything
				outSchema = Schema{Type: "string", Format: "binary"}
			} else if name == "SSE" && (pkg == "github.com/nijaru/aku" || pkg == "aku") {
				mediaType = "text/event-stream"
				outSchema = Schema{Type: "string"}
			}

			res.Content = map[string]MediaType{
				mediaType: {
					Schema: outSchema,
				},
			}
		}
		op.Responses[statusStr] = res
		addProblemResponses(g, op)

		method := strings.ToLower(r.GetMethod())
		g.doc.Paths[pattern][method] = op
	}

	return g.doc
}

type generator struct {
	doc *Document
}

func (g *generator) requestBody(
	typ reflect.Type,
	mediaTypes []string,
	required bool,
) *RequestBody {
	if len(mediaTypes) == 0 {
		mediaTypes = []string{"application/json"}
	}
	content := make(map[string]MediaType, len(mediaTypes))
	schema := g.reflectToSchema(typ)
	for _, mediaType := range mediaTypes {
		content[mediaType] = MediaType{Schema: schema}
	}
	return &RequestBody{Content: content, Required: required}
}

// GenerateOperations projects the immutable registration-time operation
// descriptors into OpenAPI. Runtime route inference is kept in Generate for
// compatibility with callers that provide their own Route values; App uses
// this function so its runtime and documentation paths share the descriptor.
func GenerateOperations(
	title, version string,
	operations []*contract.Operation,
	securitySchemes map[string]SecurityScheme,
) *Document {
	g := &generator{doc: newDocument(title, version, securitySchemes)}
	for _, operation := range operations {
		g.addOperation(operation)
	}
	return g.doc
}

func newDocument(title, version string, securitySchemes map[string]SecurityScheme) *Document {
	return &Document{
		OpenAPI: "3.0.3",
		Info: Info{
			Title:   title,
			Version: version,
		},
		Paths: make(map[string]PathItem),
		Components: &Components{
			Schemas:         make(map[string]Schema),
			SecuritySchemes: securitySchemes,
		},
	}
}

func (g *generator) addOperation(operation *contract.Operation) {
	if operation == nil || operation.Internal {
		return
	}
	pattern := operation.Pattern
	if _, ok := g.doc.Paths[pattern]; !ok {
		g.doc.Paths[pattern] = make(PathItem)
	}
	op := &Operation{
		Summary:     operation.Summary,
		Description: operation.Description,
		OperationID: operation.OperationID,
		Deprecated:  operation.Deprecated,
		Tags:        slices.Clone(operation.Tags),
		Responses:   make(map[string]Response),
		Security:    cloneSecurity(operation.Security),
	}

	schema := operation.Request
	if schema != nil {
		for _, p := range schema.Parameters {
			if p.In == "form" || p.In == "context" {
				continue
			}
			ps := g.reflectToSchema(p.Type)
			g.applyValidation(&ps, p.Validate)
			if p.Example != "" {
				ps.Example = p.Example
			}
			required := p.Required
			if p.In == "path" {
				required = true
			}
			op.Parameters = append(op.Parameters, Parameter{
				Name:     p.Name,
				In:       p.In,
				Required: required,
				Schema:   ps,
			})
		}

		if schema.Body != nil {
			op.RequestBody = g.requestBody(schema.Body, schema.BodyMediaTypes, schema.BodyRequired)
		}
		formProps := make(map[string]Schema)
		var formRequired []string
		for _, p := range schema.Parameters {
			if p.In != "form" {
				continue
			}
			ps := g.reflectToSchema(p.Type)
			g.applyValidation(&ps, p.Validate)
			formProps[p.Name] = ps
			if p.Required {
				formRequired = append(formRequired, p.Name)
			}
		}
		if len(formProps) > 0 {
			if op.RequestBody == nil {
				op.RequestBody = &RequestBody{Content: make(map[string]MediaType)}
			}
			op.RequestBody.Content["multipart/form-data"] = MediaType{Schema: Schema{
				Type:       "object",
				Properties: formProps,
				Required:   formRequired,
			}}
		}
	}

	responseContract := operation.Response
	status := responseContract.Status
	if status == 0 {
		status = operation.Status
	}
	if status == 0 {
		status = http.StatusOK
	}
	response := Response{Description: "Success"}
	for _, field := range responseContract.Fields {
		switch field.Kind {
		case "header":
			if response.Headers == nil {
				response.Headers = make(map[string]Header)
			}
			response.Headers[field.Name] = Header{Schema: g.reflectToSchema(field.Type)}
		case "cookie":
			if response.Headers == nil {
				response.Headers = make(map[string]Header)
			}
			response.Headers["Set-Cookie"] = Header{Schema: Schema{Type: "string"}}
		}
	}
	if responseContract.Kind == "redirect" {
		if response.Headers == nil {
			response.Headers = make(map[string]Header)
		}
		response.Headers["Location"] = Header{Schema: Schema{Type: "string", Format: "uri"}}
	}
	hasBody := responseContract.BodyType != nil || responseContract.Kind == "reader" ||
		responseContract.Kind == "stream" ||
		responseContract.Kind == "sse"
	if status != http.StatusNoContent && responseContract.Kind == "raw" &&
		responseContract.ContentType != "" {
		response.Content = map[string]MediaType{
			responseContract.ContentType: {Schema: Schema{}},
		}
	} else if status != http.StatusNoContent && hasBody &&
		responseContract.Kind != "redirect" &&
		responseContract.Kind != "no-content" &&
		responseContract.Kind != "upgrade" {
		mediaType := responseContract.ContentType
		if mediaType == "" {
			mediaType = "application/json"
		}
		outSchema := g.reflectToSchema(responseContract.BodyType)
		switch responseContract.Kind {
		case "reader", "stream", "bytes", "file":
			outSchema = Schema{Type: "string", Format: "binary"}
		case "sse":
			outSchema = Schema{Type: "string"}
		}
		response.Content = map[string]MediaType{mediaType: {Schema: outSchema}}
	}
	statusKey := fmt.Sprintf("%d", status)
	if responseContract.DynamicStatus {
		statusKey = "default"
	}
	op.Responses[statusKey] = response
	addProblemResponses(g, op)
	g.doc.Paths[pattern][strings.ToLower(operation.Method)] = op
}

func addProblemResponses(g *generator, operation *Operation) {
	for _, status := range []int{
		http.StatusBadRequest,
		http.StatusUnauthorized,
		http.StatusRequestEntityTooLarge,
		http.StatusUnsupportedMediaType,
		http.StatusUnprocessableEntity,
		http.StatusInternalServerError,
	} {
		statusKey := strconv.Itoa(status)
		if _, exists := operation.Responses[statusKey]; exists {
			continue
		}
		operation.Responses[statusKey] = Response{
			Description: http.StatusText(status),
			Content: map[string]MediaType{
				"application/problem+json": {Schema: problemSchema()},
			},
		}
	}
}

func problemSchema() Schema {
	return Schema{
		Type: "object",
		Properties: map[string]Schema{
			"type":   {Type: "string"},
			"title":  {Type: "string"},
			"status": {Type: "integer"},
			"detail": {Type: "string"},
			"invalid_params": {
				Type: "array",
				Items: &Schema{
					Type: "object",
					Properties: map[string]Schema{
						"name":   {Type: "string"},
						"in":     {Type: "string"},
						"reason": {Type: "string"},
					},
				},
			},
		},
	}
}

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

func (g *generator) reflectToSchema(t reflect.Type) Schema {
	if t == nil {
		return Schema{}
	}

	original := t
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	if original.Implements(reflect.TypeFor[io.Reader]()) {
		return Schema{Type: "string", Format: "binary"}
	}

	// Special check for common binary types
	if t.Name() == "FileHeader" && t.PkgPath() == "mime/multipart" {
		return Schema{Type: "string", Format: "binary"}
	}
	if t == reflect.TypeFor[time.Time]() {
		return Schema{Type: "string", Format: "date-time"}
	}

	switch t.Kind() {
	case reflect.String:
		return Schema{Type: "string"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return Schema{Type: "integer"}
	case reflect.Uint,
		reflect.Uint8,
		reflect.Uint16,
		reflect.Uint32,
		reflect.Uint64,
		reflect.Uintptr:
		return Schema{Type: "integer", Format: "uint64"}
	case reflect.Bool:
		return Schema{Type: "boolean"}
	case reflect.Float32, reflect.Float64:
		return Schema{Type: "number"}
	case reflect.Array, reflect.Slice:
		items := g.reflectToSchema(t.Elem())
		return Schema{Type: "array", Items: &items}
	case reflect.Interface:
		return Schema{}
	case reflect.Struct:
		name := t.Name()
		if name == "" {
			// Anonymous struct, inline it
			return g.buildStructSchema(t)
		}

		// Named struct, move to components
		// Use fully qualified name to avoid collisions
		key := name
		if pkg := t.PkgPath(); pkg != "" {
			// Clean up test package suffixes (e.g., github.com/nijaru/aku/tests_test -> github.com/nijaru/aku)
			pkg = strings.TrimSuffix(pkg, "_test")
			pkg = strings.TrimSuffix(pkg, "/tests")
			key = strings.ReplaceAll(pkg, "/", ".") + "." + name
		}

		if _, ok := g.doc.Components.Schemas[key]; !ok {
			// Placeholder to prevent infinite recursion
			g.doc.Components.Schemas[key] = Schema{Type: "object"}
			g.doc.Components.Schemas[key] = g.buildStructSchema(t)
		}
		return Schema{Ref: "#/components/schemas/" + key}
	case reflect.Map:
		props := g.reflectToSchema(t.Elem())
		return Schema{Type: "object", AdditionalProperties: &props}
	default:
		return Schema{Type: "string"}
	}
}

func (g *generator) applyValidation(s *Schema, tag string) {
	if tag == "" {
		return
	}
	parts := strings.SplitSeq(tag, ",")
	for part := range parts {
		kv := strings.Split(part, "=")
		key := kv[0]
		var val string
		if len(kv) > 1 {
			val = kv[1]
		}

		switch key {
		case "min":
			if s.Type == "string" {
				if v, err := strconv.Atoi(val); err == nil {
					s.MinLength = &v
				}
			} else if s.Type == "integer" || s.Type == "number" {
				if v, err := strconv.ParseFloat(val, 64); err == nil {
					s.Minimum = &v
				}
			} else if s.Type == "array" {
				if v, err := strconv.Atoi(val); err == nil {
					s.MinItems = &v
				}
			}
		case "max":
			if s.Type == "string" {
				if v, err := strconv.Atoi(val); err == nil {
					s.MaxLength = &v
				}
			} else if s.Type == "integer" || s.Type == "number" {
				if v, err := strconv.ParseFloat(val, 64); err == nil {
					s.Maximum = &v
				}
			} else if s.Type == "array" {
				if v, err := strconv.Atoi(val); err == nil {
					s.MaxItems = &v
				}
			}
		case "email":
			s.Format = "email"
		case "uuid":
			s.Format = "uuid"
		case "url":
			s.Format = "url"
		case "hostname":
			s.Format = "hostname"
		case "ipv4":
			s.Format = "ipv4"
		case "ipv6":
			s.Format = "ipv6"
		case "oneof":
			if val == "" {
				continue
			}
			options := strings.Split(val, " ")
			for _, opt := range options {
				// Parse based on target type
				if s.Type == "integer" {
					if v, err := strconv.Atoi(opt); err == nil {
						s.Enum = append(s.Enum, v)
					}
				} else if s.Type == "number" {
					if v, err := strconv.ParseFloat(opt, 64); err == nil {
						s.Enum = append(s.Enum, v)
					}
				} else {
					s.Enum = append(s.Enum, opt)
				}
			}
		}
	}
}

func (g *generator) buildStructSchema(t reflect.Type) Schema {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	s := Schema{Type: "object", Properties: make(map[string]Schema)}
	for f := range t.Fields() {
		if f.PkgPath != "" {
			continue
		}

		// Support embedded fields
		if f.Anonymous && f.Tag.Get("json") == "" {
			embedded := g.buildStructSchema(f.Type)
			maps.Copy(s.Properties, embedded.Properties)
			s.Required = append(s.Required, embedded.Required...)
			continue
		}

		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name := f.Name
		omitEmpty := false
		if tag != "" {
			if before, _, ok := strings.Cut(tag, ","); ok {
				if before != "" {
					name = before
				}
				omitEmpty = strings.Contains(tag, ",omitempty")
			} else {
				name = tag
			}
		}

		propSchema := g.reflectToSchema(f.Type)
		g.applyValidation(&propSchema, f.Tag.Get("validate"))
		if ex := f.Tag.Get("example"); ex != "" {
			propSchema.Example = ex
		}
		if f.Type.Kind() != reflect.Pointer && !omitEmpty {
			s.Required = append(s.Required, name)
		}
		s.Properties[name] = propSchema
	}
	return s
}
