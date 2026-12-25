package aku

import (
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
)

// NewValidator configures go-playground validation errors to use wire names.
// Register custom rules before passing the validator to Build.
func NewValidator() *validator.Validate {
	v := validator.New()
	v.RegisterTagNameFunc(func(field reflect.StructField) string {
		for _, tag := range []string{"json", "query", "header", "cookie", "path", "form"} {
			name, _, _ := strings.Cut(field.Tag.Get(tag), ",")
			if name != "" && name != "-" {
				return name
			}
		}
		return field.Name
	})
	return v
}
