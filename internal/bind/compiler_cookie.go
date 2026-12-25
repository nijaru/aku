package bind

import (
	"context"
	"errors"
	"net/http"
	"reflect"
)

// compileCookie creates an extractor for scalar request cookies. Cookies are
// intentionally modeled as one value per name; applications that need session
// or signing policy should keep that work in middleware or application code.
func compileCookie(sectionIdx int, typ reflect.Type) (internalExtractor, []Parameter) {
	if typ.Kind() != reflect.Struct {
		return func(context.Context, *http.Request, reflect.Value, *Config) error { return nil }, nil
	}

	type cookieStep struct {
		fieldIdx int
		name     string
		required bool
		coercer  Coercer
	}
	var steps []cookieStep
	var params []Parameter

	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if field.PkgPath != "" {
			continue
		}
		name := field.Tag.Get("cookie")
		if name == "" {
			continue
		}
		steps = append(steps, cookieStep{
			fieldIdx: i,
			name:     name,
			required: fieldRequired(field),
			coercer:  PrecompileCoercer(field.Type),
		})
		params = append(params, Parameter{
			Name:     name,
			In:       "cookie",
			Type:     field.Type,
			Required: fieldRequired(field),
			Validate: field.Tag.Get("validate"),
			Message:  field.Tag.Get("msg"),
			Example:  field.Tag.Get("example"),
		})
	}

	return func(_ context.Context, r *http.Request, v reflect.Value, _ *Config) error {
		section := sectionValue(v, sectionIdx)
		for _, step := range steps {
			cookie, err := r.Cookie(step.name)
			if errors.Is(err, http.ErrNoCookie) {
				if step.required {
					return &BindError{
						Field:  step.name,
						Source: "cookie",
						Err:    errors.New("is required"),
					}
				}
				continue
			}
			if err != nil {
				return &BindError{Field: step.name, Source: "cookie", Err: err}
			}
			if err := step.coercer(cookie.Value, section.Field(step.fieldIdx)); err != nil {
				return &BindError{Field: step.name, Source: "cookie", Err: err}
			}
		}
		return nil
	}, params
}
