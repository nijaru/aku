package aku

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"reflect"

	"github.com/nijaru/aku/internal/contract"
	"github.com/nijaru/aku/internal/render"
)

type responseMode uint8

const (
	responseJSON responseMode = iota
	responseReader
	responseStream
	responseSSE
	responseBody
	responseStruct
)

type responseFieldKind uint8

const (
	responseStatusField responseFieldKind = iota + 1
	responseHeaderField
	responseCookieField
	responseBodyField
)

type responseField struct {
	index []int
	kind  responseFieldKind
	name  string
}

type responsePlan struct {
	mode        responseMode
	status      int
	outputType  reflect.Type
	contentType string
	fields      []responseField
}

func (p responsePlan) descriptor() contract.Response {
	response := contract.Response{
		Status:      p.status,
		OutputType:  p.outputType,
		ContentType: p.contentType,
		Kind:        responseKindName(p.mode),
	}
	baseOutputType := dereferenceType(p.outputType)
	if p.mode == responseBody &&
		(baseOutputType == redirectType || baseOutputType == noContentType) {
		response.DynamicStatus = true
	}
	for _, field := range p.fields {
		response.Fields = append(response.Fields, contract.ResponseField{
			Kind: responseFieldName(field.kind),
			Name: field.name,
			Type: fieldType(p.outputType, field.index),
		})
		if field.kind == responseBodyField {
			response.BodyType = fieldType(p.outputType, field.index)
			response.ContentType = responseContentTypeForType(response.BodyType)
			response.Kind = responseKindForType(response.BodyType)
		}
		if field.kind == responseStatusField {
			response.DynamicStatus = true
		}
	}
	if response.BodyType == nil && p.mode == responseBody {
		response.BodyType = dereferenceType(p.outputType)
		response.ContentType = responseContentTypeForType(response.BodyType)
		response.Kind = responseKindForType(response.BodyType)
	}
	if response.BodyType == nil && p.mode == responseJSON {
		response.BodyType = p.outputType
	}
	if response.ContentType == "" {
		response.ContentType = responseContentTypeForMode(p.mode)
	}
	if p.contentType != "" {
		response.ContentType = p.contentType
	}
	return response
}

func responseKindName(mode responseMode) string {
	switch mode {
	case responseReader:
		return "reader"
	case responseStream:
		return "stream"
	case responseSSE:
		return "sse"
	case responseBody:
		return "body"
	case responseStruct:
		return "struct"
	default:
		return "json"
	}
}

func responseKindForType(typ reflect.Type) string {
	switch dereferenceType(typ) {
	case textType:
		return "text"
	case htmlType:
		return "html"
	case bytesType:
		return "bytes"
	case redirectType:
		return "redirect"
	case fileResponseType:
		return "file"
	case noContentType:
		return "no-content"
	case streamType:
		return "stream"
	case sseType:
		return "sse"
	default:
		return "json"
	}
}

func responseFieldName(kind responseFieldKind) string {
	switch kind {
	case responseStatusField:
		return "status"
	case responseHeaderField:
		return "header"
	case responseCookieField:
		return "cookie"
	case responseBodyField:
		return "body"
	default:
		return "unknown"
	}
}

func fieldType(outputType reflect.Type, index []int) reflect.Type {
	base := dereferenceType(outputType)
	if base == nil || base.Kind() != reflect.Struct {
		return nil
	}
	return base.FieldByIndex(index).Type
}

func responseContentTypeForMode(mode responseMode) string {
	switch mode {
	case responseReader:
		return "application/octet-stream"
	case responseStream:
		return "*/*"
	case responseSSE:
		return "text/event-stream"
	default:
		return "application/json"
	}
}

func responseContentTypeForType(typ reflect.Type) string {
	base := dereferenceType(typ)
	switch base {
	case textType:
		return "text/plain"
	case htmlType:
		return "text/html"
	case bytesType:
		return "application/octet-stream"
	case fileResponseType, streamType:
		return "*/*"
	case redirectType, noContentType:
		return ""
	case sseType:
		return "text/event-stream"
	default:
		return "application/json"
	}
}

func handleResponseWriteError(app *policy, w http.ResponseWriter, r *http.Request, err error) {
	if _, committed := errors.AsType[*render.CommittedError](err); committed {
		app.observeError(r.Context(), err)
		return
	}
	handleError(app, w, r, err)
}

func (a *policy) observeError(ctx context.Context, err error) {
	if a.observe != nil {
		a.observe(ctx, err)
	}
}

var (
	readerType       = reflect.TypeFor[io.Reader]()
	streamType       = reflect.TypeFor[Stream]()
	sseType          = reflect.TypeFor[SSE]()
	textType         = reflect.TypeFor[Text]()
	htmlType         = reflect.TypeFor[HTML]()
	bytesType        = reflect.TypeFor[Bytes]()
	redirectType     = reflect.TypeFor[Redirect]()
	fileResponseType = reflect.TypeFor[FileResponse]()
	noContentType    = reflect.TypeFor[NoContent]()
	cookieType       = reflect.TypeFor[http.Cookie]()
)

func compileResponse[Out any](status int, contentType string) (responsePlan, error) {
	typ := reflect.TypeFor[Out]()
	plan := responsePlan{
		status:      status,
		outputType:  typ,
		contentType: contentType,
	}

	base := dereferenceType(typ)
	if base == redirectType && status == http.StatusOK {
		status = http.StatusFound
		plan.status = status
	}
	if base == noContentType && status == http.StatusOK {
		status = http.StatusNoContent
		plan.status = status
	}
	switch {
	case implementsReader(typ):
		plan.mode = responseReader
	case base == streamType:
		plan.mode = responseStream
	case base == sseType:
		plan.mode = responseSSE
	case isBodyType(base):
		plan.mode = responseBody
	case base.Kind() == reflect.Struct:
		for i := 0; i < base.NumField(); i++ {
			field := base.Field(i)
			if field.PkgPath != "" {
				continue
			}
			if tag, ok := field.Tag.Lookup("status"); ok {
				if tag != "" {
					return responsePlan{}, fmt.Errorf(
						"response field %s: status tag must be empty",
						field.Name,
					)
				}
				if !isIntField(field.Type) {
					return responsePlan{}, fmt.Errorf(
						"response field %s: status must be an int",
						field.Name,
					)
				}
				plan.fields = append(
					plan.fields,
					responseField{index: []int{i}, kind: responseStatusField},
				)
			}
			if name, ok := field.Tag.Lookup("header"); ok {
				if name == "" {
					return responsePlan{}, fmt.Errorf(
						"response field %s: header name must not be empty",
						field.Name,
					)
				}
				if !isHeaderField(field.Type) {
					return responsePlan{}, fmt.Errorf(
						"response field %s: header must be string or []string",
						field.Name,
					)
				}
				plan.fields = append(
					plan.fields,
					responseField{index: []int{i}, kind: responseHeaderField, name: name},
				)
			}
			if _, ok := field.Tag.Lookup("cookie"); ok {
				if !isCookieField(field.Type) {
					return responsePlan{}, fmt.Errorf(
						"response field %s: cookie must be http.Cookie or a slice of cookies",
						field.Name,
					)
				}
				plan.fields = append(
					plan.fields,
					responseField{index: []int{i}, kind: responseCookieField},
				)
			}
			if tag, ok := field.Tag.Lookup("body"); ok {
				if tag != "" {
					return responsePlan{}, fmt.Errorf(
						"response field %s: body tag must be empty",
						field.Name,
					)
				}
				for _, existing := range plan.fields {
					if existing.kind == responseBodyField {
						return responsePlan{}, errors.New(
							"response output may declare only one body field",
						)
					}
				}
				plan.fields = append(
					plan.fields,
					responseField{index: []int{i}, kind: responseBodyField},
				)
			}
		}
		if len(plan.fields) > 0 {
			plan.mode = responseStruct
		}
	}
	if contentType != "" && contentType != "text/event-stream" {
		if base == sseType {
			return responsePlan{}, errors.New(
				"SSE responses must use text/event-stream",
			)
		}
		for _, field := range plan.fields {
			if field.kind == responseBodyField &&
				dereferenceType(fieldType(typ, field.index)) == sseType {
				return responsePlan{}, errors.New(
					"SSE responses must use text/event-stream",
				)
			}
		}
	}

	return plan, nil
}

func bodyless(status int) bool {
	return status == http.StatusNoContent || status == http.StatusResetContent ||
		status == http.StatusNotModified
}

// A bodyless response still transfers ownership of its reader to Aku.
func closeUnusedBody(body any) error {
	if stream, ok := streamResponse(body); ok {
		body = stream.Reader
	}
	if reader, ok := body.(io.ReadCloser); ok && !isNilReader(reader) {
		return reader.Close()
	}
	return nil
}

func (p responsePlan) write(w http.ResponseWriter, r *http.Request, out any) error {
	if p.contentType != "" {
		setDefaultContentType(w, p.contentType)
	}
	if bodyless(p.status) && p.mode != responseBody && p.mode != responseStruct {
		if err := closeUnusedBody(out); err != nil {
			return err
		}
		w.WriteHeader(p.status)
		return nil
	}

	switch p.mode {
	case responseReader:
		reader, ok := out.(io.Reader)
		if !ok || isNilReader(reader) {
			return errors.New("reader response is nil")
		}
		contentType := p.contentType
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		return render.Reader(w, p.status, reader, contentType)
	case responseStream:
		s, ok := streamResponse(out)
		if !ok || isNilReader(s.Reader) {
			return errors.New("stream response is nil")
		}
		contentType := s.ContentType
		if p.contentType != "" {
			contentType = p.contentType
		}
		return render.Reader(w, p.status, s.Reader, contentType)
	case responseSSE:
		return writeSSEResponse(w, r, out)
	case responseBody:
		return writeBodyValue(w, r, p.status, reflect.ValueOf(out), p.contentType)
	case responseStruct:
		return p.writeStruct(w, r, out)
	default:
		return writeJSONResponse(w, p.status, out)
	}
}

func (p responsePlan) writeStruct(w http.ResponseWriter, r *http.Request, out any) error {
	v, ok := dereferenceValue(reflect.ValueOf(out))
	if !ok || v.Type() != dereferenceType(p.outputType) {
		return errors.New("response output is nil")
	}

	status := p.status
	// Roll back success metadata if preparing the body fails.
	before := w.Header().Clone()
	if metadata, ok := v.Interface().(interface{ responseHeaders() http.Header }); ok {
		for name, values := range metadata.responseHeaders() {
			for _, value := range values {
				w.Header().Add(name, value)
			}
		}
	}
	var body reflect.Value
	for _, field := range p.fields {
		value := v.FieldByIndex(field.index)
		switch field.kind {
		case responseStatusField:
			if value.Kind() == reflect.Pointer {
				if !value.IsNil() && value.Elem().Int() != 0 {
					status = int(value.Elem().Int())
				}
			} else if value.Int() != 0 {
				status = int(value.Int())
			}
		case responseHeaderField:
			writeResponseHeader(w.Header(), field.name, value)
		case responseCookieField:
			writeResponseCookies(w, value)
		case responseBodyField:
			body = value
		}
	}
	var err error
	if status < 200 || status > 599 {
		err = fmt.Errorf("invalid response status %d", status)
	} else if !body.IsValid() {
		w.WriteHeader(status)
		return nil
	} else {
		err = writeBodyValue(w, r, status, body, p.contentType)
	}
	if err != nil {
		if _, committed := errors.AsType[*render.CommittedError](err); !committed {
			clear(w.Header())
			maps.Copy(w.Header(), before)
		}
	}
	return err
}

func writeBodyValue(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	value reflect.Value,
	contentType string,
) error {
	if bodyless(status) && (!value.IsValid() || dereferenceType(value.Type()) != noContentType) {
		if value.IsValid() {
			if err := closeUnusedBody(value.Interface()); err != nil {
				return err
			}
		}
		w.WriteHeader(status)
		return nil
	}
	if value.IsValid() && value.CanInterface() {
		if reader, ok := value.Interface().(io.Reader); ok {
			if isNilReader(reader) {
				return errors.New("reader response is nil")
			}
			if contentType == "" {
				contentType = "application/octet-stream"
			}
			return render.Reader(w, status, reader, contentType)
		}
	}

	value, ok := dereferenceValue(value)
	if !ok {
		w.WriteHeader(status)
		return nil
	}

	typ := value.Type()
	switch typ {
	case textType:
		setDefaultContentType(w, "text/plain; charset=utf-8")
		w.WriteHeader(status)
		_, err := io.WriteString(w, string(value.String()))
		return render.Committed(err)
	case htmlType:
		setDefaultContentType(w, "text/html; charset=utf-8")
		w.WriteHeader(status)
		_, err := io.WriteString(w, string(value.String()))
		return render.Committed(err)
	case bytesType:
		setDefaultContentType(w, "application/octet-stream")
		w.WriteHeader(status)
		_, err := w.Write(value.Bytes())
		return render.Committed(err)
	case redirectType:
		redirect := value.Interface().(Redirect)
		if redirect.Status == 0 {
			redirect.Status = status
			if status == http.StatusOK {
				redirect.Status = http.StatusFound
			}
		}
		if redirect.Status < 300 || redirect.Status >= 400 {
			return fmt.Errorf("redirect status must be 3xx, got %d", redirect.Status)
		}
		http.Redirect(w, r, redirect.Location, redirect.Status)
		return nil
	case fileResponseType:
		file := value.Interface().(FileResponse)
		if file.Content == nil {
			return errors.New("file response content is nil")
		}
		if file.ContentType != "" && w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", file.ContentType)
		}
		http.ServeContent(w, r, file.Name, file.ModTime, file.Content)
		return nil
	case noContentType:
		noContent := value.Interface().(NoContent)
		if noContent.Status == 0 {
			noContent.Status = status
			if status == http.StatusOK {
				noContent.Status = http.StatusNoContent
			}
		}
		if noContent.Status < 200 || noContent.Status > 599 {
			return fmt.Errorf("invalid response status %d", noContent.Status)
		}
		w.WriteHeader(noContent.Status)
		return nil
	case streamType:
		stream, ok := streamResponse(value.Interface())
		if !ok || isNilReader(stream.Reader) {
			return errors.New("stream response is nil")
		}
		streamContentType := stream.ContentType
		if contentType != "" {
			streamContentType = contentType
		}
		return render.Reader(w, status, stream.Reader, streamContentType)
	case sseType:
		return writeSSEResponse(w, r, value.Interface())
	}

	return writeJSONResponse(w, status, value.Interface())
}

func writeJSONResponse(w http.ResponseWriter, status int, value any) error {
	return render.JSON(w, status, value)
}

func writeSSEResponse(w http.ResponseWriter, r *http.Request, out any) error {
	sse, ok := sseResponse(out)
	if !ok || sse.Send == nil {
		return errors.New("sse response is nil")
	}
	// Event is an alias for render.SSEEvent, so the channel passes
	// through directly without a forwarding goroutine.
	return render.SSE(w, r, sse.Send)
}

func writeResponseHeader(header http.Header, name string, value reflect.Value) {
	if value.Kind() == reflect.String {
		header.Set(name, value.String())
		return
	}
	for i := 0; i < value.Len(); i++ {
		header.Add(name, value.Index(i).String())
	}
}

func writeResponseCookies(w http.ResponseWriter, value reflect.Value) {
	value, ok := dereferenceValue(value)
	if !ok {
		return
	}
	if value.Type() == cookieType {
		cookie := value.Interface().(http.Cookie)
		http.SetCookie(w, &cookie)
		return
	}
	for i := 0; i < value.Len(); i++ {
		cookie := value.Index(i)
		if cookie.Kind() == reflect.Pointer {
			if cookie.IsNil() {
				continue
			}
			http.SetCookie(w, cookie.Interface().(*http.Cookie))
			continue
		}
		cookieValue := cookie.Interface().(http.Cookie)
		http.SetCookie(w, &cookieValue)
	}
}

func setDefaultContentType(w http.ResponseWriter, contentType string) {
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", contentType)
	}
}

func dereferenceType(typ reflect.Type) reflect.Type {
	for typ != nil && typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	return typ
}

func dereferenceValue(value reflect.Value) (reflect.Value, bool) {
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return reflect.Value{}, false
		}
		value = value.Elem()
	}
	return value, value.IsValid()
}

func implementsReader(typ reflect.Type) bool {
	return typ != nil && typ.Implements(readerType)
}

func isBodyType(typ reflect.Type) bool {
	return typ == textType || typ == htmlType || typ == bytesType || typ == redirectType ||
		typ == fileResponseType || typ == noContentType
}

func isIntField(typ reflect.Type) bool {
	return typ.Kind() == reflect.Int ||
		(typ.Kind() == reflect.Pointer && typ.Elem().Kind() == reflect.Int)
}

func isHeaderField(typ reflect.Type) bool {
	if typ.Kind() == reflect.String {
		return true
	}
	return typ.Kind() == reflect.Slice && typ.Elem().Kind() == reflect.String
}

func isCookieField(typ reflect.Type) bool {
	if typ == cookieType || (typ.Kind() == reflect.Pointer && typ.Elem() == cookieType) {
		return true
	}
	if typ.Kind() != reflect.Slice {
		return false
	}
	return typ.Elem() == cookieType ||
		(typ.Elem().Kind() == reflect.Pointer && typ.Elem().Elem() == cookieType)
}
