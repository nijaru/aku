package contract

import (
	"reflect"

	"github.com/nijaru/aku/internal/bind"
)

// Operation is the immutable registration-time description shared by runtime
// dispatch and OpenAPI projection. It intentionally remains internal.
type Operation struct {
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
	Request     *bind.Schema
	Response    Response
}

// Response describes the response plan without retaining executable closures.
type Response struct {
	Kind          string
	Status        int
	OutputType    reflect.Type
	BodyType      reflect.Type
	ContentType   string
	DynamicStatus bool
	Fields        []ResponseField
}

type ResponseField struct {
	Kind string
	Name string
	Type reflect.Type
}
