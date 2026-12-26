package bind

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"mime/multipart"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
)

// Config holds configuration for the binder extractors.
type Config struct {
	MaxMultipartMemory int64
	MaxBodyBytes       int64
	StrictQuery        bool
	StrictHeader       bool
	StrictJSON         bool
}

// Extractor is a precompiled function that populates an input struct
// from an HTTP request.
type Extractor[T any] func(context.Context, *http.Request, *T, reflect.Value, *Config) error

// internalExtractor is used internally by the compiler to bind sections.
type internalExtractor func(context.Context, *http.Request, reflect.Value, *Config) error

// Schema describes the structure of an input type for documentation purposes.
type Schema struct {
	Parameters     []Parameter
	Body           reflect.Type
	BodyRequired   bool
	BodyMediaTypes []string
	Auth           []AuthScheme
}

// AuthScheme describes an authentication scheme for OpenAPI documentation
type AuthScheme struct {
	Name        string // e.g. "bearerAuth", "ApiKeyAuth"
	Type        string // "http" | "apiKey"
	Scheme      string // For http: "bearer"
	In          string // For apiKey: "header" | "query"
	ParamName   string // For apiKey: the header or query param name
	BearerFmt   string // For http bearer: "JWT"
	Required    bool
	Description string
}

// Parameter describes a single input parameter from the path, query, or headers.
type Parameter struct {
	Name     string
	In       string // "path", "query", "header", "cookie", "form"
	Type     reflect.Type
	Required bool
	Validate string
	Message  string
	Example  string
}

// BindError represents an error that occurred during request extraction or validation.
type BindError struct {
	Field     string
	Source    string // "path", "query", "header", "body"
	Err       error
	Challenge string // Optional WWW-Authenticate challenge for auth failures.
}

func validatedSections[T any]() ([]inputSection, error) {
	typ := reflect.TypeFor[T]()
	if typ.Kind() == reflect.Interface {
		return nil, nil
	}
	if typ.Kind() != reflect.Struct {
		return nil, fmt.Errorf("input type must be a struct or interface, got %s", typ)
	}

	sections, err := inputSections(typ)
	if err != nil {
		return nil, err
	}
	for _, s := range sections {
		switch s.name {
		case "Body", "Ctx":
			continue
		case "Auth":
			err = validateAuthFields(s.typ, s.index == rootSection)
		default:
			err = validateTaggedFields(s.typ, strings.ToLower(s.name), s.name)
		}
		if err != nil {
			return nil, err
		}
	}
	return sections, nil
}

const rootSection = -1

func sectionValue(v reflect.Value, index int) reflect.Value {
	if index == rootSection {
		return v
	}
	return v.Field(index)
}

type inputSection struct {
	name  string
	index int
	typ   reflect.Type
}

// Flat fields share one scan of the input per source. Explicit tags take
// precedence over conventional section names, including Body and Query.
func inputSections(typ reflect.Type) ([]inputSection, error) {
	var sections []inputSection
	flat := make(map[string]bool)
	var hasBody, hasForm bool
	for field := range typ.Fields() {
		if !field.IsExported() {
			continue
		}
		name := ""
		for _, source := range []string{"Path", "Query", "Header", "Cookie", "Auth", "Body"} {
			tag, ok := field.Tag.Lookup(strings.ToLower(source))
			if !ok {
				continue
			}
			if name != "" {
				return nil, fmt.Errorf("%s has multiple input sources", field.Name)
			}
			if tag == "" && source != "Body" {
				return nil, fmt.Errorf("%s has empty %s tag", field.Name, source)
			}
			name = source
		}
		s := inputSection{name, field.Index[0], field.Type}
		if name == "" {
			s.name = field.Name
			switch s.name {
			case "Body":
			case "Path", "Query", "Header", "Cookie", "Auth", "Form", "Ctx":
				if field.Type.Kind() != reflect.Struct {
					return nil, fmt.Errorf(
						"%s section must be a struct, got %s",
						field.Name,
						field.Type,
					)
				}
			default:
				continue
			}
		} else if name != "Body" {
			if flat[name] {
				continue
			}
			flat[name] = true
			s.index, s.typ = rootSection, typ
		}
		switch s.name {
		case "Body":
			if hasBody {
				return nil, errors.New("input cannot declare multiple bodies")
			}
			hasBody = true
		case "Form":
			hasForm = true
		}
		sections = append(sections, s)
	}
	if hasBody && hasForm {
		return nil, errors.New("input cannot declare both Body and Form sections")
	}
	return sections, nil
}

func validateTaggedFields(typ reflect.Type, tagName, prefix string) error {
	return validateTaggedFieldsStack(typ, tagName, prefix, make(map[reflect.Type]bool))
}

func validateTaggedFieldsStack(
	typ reflect.Type,
	tagName, prefix string,
	stack map[reflect.Type]bool,
) error {
	if typ.Kind() != reflect.Struct {
		return nil
	}
	if stack[typ] {
		return fmt.Errorf("recursive %s binding through %s", tagName, prefix)
	}
	stack[typ] = true
	defer delete(stack, typ)

	fileHeaderType := reflect.TypeFor[*multipart.FileHeader]()
	fileHeaderSliceType := reflect.TypeFor[[]*multipart.FileHeader]()
	for field := range typ.Fields() {
		if field.PkgPath != "" {
			continue
		}
		tag := field.Tag.Get(tagName)
		if tag == "" {
			continue
		}

		name := prefix + "." + field.Name
		if tagName == "form" &&
			(field.Type == fileHeaderType || field.Type == fileHeaderSliceType) {
			continue
		}

		if tagName == "path" || tagName == "cookie" {
			if err := validateCoercer(field.Type); err != nil {
				return fmt.Errorf("%s (%s): %w", name, tag, err)
			}
			continue
		}
		base := field.Type
		for base.Kind() == reflect.Pointer {
			base = base.Elem()
		}
		if nestedParameter(base) {
			if err := validateTaggedFieldsStack(base, tagName, name, stack); err != nil {
				return err
			}
			continue
		}

		if field.Type.Kind() == reflect.Slice {
			if err := validateCoercer(field.Type.Elem()); err != nil {
				return fmt.Errorf("%s (%s): %w", name, tag, err)
			}
			continue
		}
		if field.Type.Kind() == reflect.Map {
			if err := validateCoercer(field.Type.Key()); err != nil {
				return fmt.Errorf("%s (%s) map key: %w", name, tag, err)
			}
			if err := validateCoercer(field.Type.Elem()); err != nil {
				return fmt.Errorf("%s (%s) map value: %w", name, tag, err)
			}
			continue
		}
		if err := validateCoercer(field.Type); err != nil {
			return fmt.Errorf("%s (%s): %w", name, tag, err)
		}
	}
	return nil
}

// Structs with a scalar coercer (including time.Time and url.URL) are leaves.
func nestedParameter(base reflect.Type) bool {
	return base.Kind() == reflect.Struct && validateCoercer(base) != nil
}

func validateCoercer(typ reflect.Type) error {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.Implements(textUnmarshalerType) ||
		reflect.PointerTo(typ).Implements(textUnmarshalerType) ||
		typ.Implements(binderType) ||
		reflect.PointerTo(typ).Implements(binderType) ||
		typ == durationType ||
		typ == urlType {
		return nil
	}
	switch typ.Kind() {
	case reflect.String, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Bool, reflect.Float32, reflect.Float64:
		return nil
	default:
		return errors.New("unsupported type: " + typ.String())
	}
}

func (e *BindError) Error() string {
	if e.Field != "" {
		return fmt.Sprintf("%s %q: %v", e.Source, e.Field, e.Err)
	}
	return fmt.Sprintf("%s: %v", e.Source, e.Err)
}

func (e *BindError) Unwrap() error {
	return e.Err
}

func fieldRequired(field reflect.StructField) bool {
	required := field.Type.Kind() != reflect.Pointer
	for option := range strings.SplitSeq(field.Tag.Get("aku"), ",") {
		switch strings.TrimSpace(option) {
		case "optional":
			required = false
		case "required":
			required = true
		}
	}
	return required
}

// Compile validates the declaration and derives both extraction and the schema
// from the same section list.
func Compile[T any](mediaTypes []string) (Extractor[T], *Schema, error) {
	sections, err := validatedSections[T]()
	if err != nil {
		return nil, nil, err
	}
	typ := reflect.TypeFor[T]()
	schema := &Schema{}
	bodyMediaTypes := []string{"application/json"}
	for _, mediaType := range mediaTypes {
		if !slices.Contains(bodyMediaTypes, mediaType) {
			bodyMediaTypes = append(bodyMediaTypes, mediaType)
		}
	}

	// Build up a list of step functions that each handle one section
	// (Path, Query, Header, Body) and execute them in order at runtime.
	var steps []internalExtractor

	for _, s := range sections {
		i := s.index
		switch s.name {
		case "Path":
			ex, params := compilePath(i, s.typ)
			steps = append(steps, internalExtractor(ex))
			schema.Parameters = append(schema.Parameters, params...)
		case "Query":
			ex, params := compileQuery(i, s.typ)
			steps = append(steps, internalExtractor(ex))
			schema.Parameters = append(schema.Parameters, params...)
		case "Header":
			ex, params := compileHeader(i, s.typ)
			steps = append(steps, internalExtractor(ex))
			schema.Parameters = append(schema.Parameters, params...)
		case "Cookie":
			ex, params := compileCookie(i, s.typ)
			steps = append(steps, internalExtractor(ex))
			schema.Parameters = append(schema.Parameters, params...)
		case "Form":
			ex, params := compileForm(i, s.typ)
			steps = append(steps, internalExtractor(ex))
			schema.Parameters = append(schema.Parameters, params...)
		case "Body":
			field := typ.Field(i)
			steps = append(
				steps,
				internalExtractor(compileBody(i, field.Type, fieldRequired(field), bodyMediaTypes)),
			)
			schema.Body = field.Type
			schema.BodyRequired = fieldRequired(field)
			schema.BodyMediaTypes = slices.Clone(bodyMediaTypes)
		case "Ctx":
			ex, params := compileCtx(i, s.typ)
			steps = append(steps, internalExtractor(ex))
			schema.Parameters = append(schema.Parameters, params...)
		case "Auth":
			ex, auth := compileAuth(i, s.typ)
			steps = append(steps, internalExtractor(ex))
			schema.Auth = append(schema.Auth, auth...)
		}
	}

	// If the type implements interface{ Validate() error }, call it after extraction.
	var validator func(*T) error
	if _, ok := any((*T)(nil)).(interface{ Validate() error }); ok {
		validator = func(t *T) error {
			return any(t).(interface{ Validate() error }).Validate()
		}
	}

	// The returned Extractor simply runs all the compiled steps.
	return func(ctx context.Context, r *http.Request, t *T, v reflect.Value, cfg *Config) error {
		// URL.Query silently drops malformed pairs. Validate before any
		// extractor sees a partial query, without allocating for ordinary keys.
		if raw := r.URL.RawQuery; strings.ContainsAny(raw, "%;") {
			if _, err := url.ParseQuery(raw); err != nil {
				return invalidQuery()
			}
		}
		for _, step := range steps {
			if err := step(ctx, r, v, cfg); err != nil {
				return err
			}
		}
		if err := validateStrictInputs(r, schema, cfg); err != nil {
			return err
		}
		if validator != nil {
			return validator(t)
		}
		return nil
	}, schema, nil
}

// GetCustomMessages extracts the 'msg' tag from all fields of a struct and its sub-structs.
// It maps the tag name (e.g. from query, json, etc.) to the custom error message.
func GetCustomMessages(typ reflect.Type) map[string]string {
	return getCustomMessages(typ, make(map[reflect.Type]bool))
}

func getCustomMessages(typ reflect.Type, stack map[reflect.Type]bool) map[string]string {
	if typ == nil {
		return nil
	}
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct {
		return nil
	}
	if stack[typ] {
		return nil
	}
	stack[typ] = true
	defer delete(stack, typ)

	msgs := make(map[string]string)
	for field := range typ.Fields() {
		if field.PkgPath != "" {
			continue
		}

		// Recurse into common Aku sections
		switch field.Name {
		case "Path", "Query", "Header", "Cookie", "Form", "Body", "Ctx", "Auth":
			maps.Copy(msgs, getCustomMessages(field.Type, stack))
			continue
		}

		msg := field.Tag.Get("msg")
		if msg == "" {
			continue
		}

		name := field.Name
		// Check tags in priority order
		for _, tag := range []string{"json", "query", "header", "cookie", "path", "form"} {
			if t := field.Tag.Get(tag); t != "" {
				name, _, _ = strings.Cut(t, ",")
				break
			}
		}
		msgs[name] = msg
	}
	return msgs
}
