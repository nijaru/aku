package aku

import (
	"context"
	"errors"
	"net/http"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/nijaru/aku/internal/bind"
	"github.com/nijaru/aku/internal/contract"
)

// WebsocketHandler is a typesafe websocket handler.
type WebsocketHandler[In any, Msg any] func(ctx context.Context, in In, ws *Websocket[Msg]) error

// Websocket is a typesafe wrapper around a websocket connection.
type Websocket[Msg any] struct {
	conn *websocket.Conn
}

// Receive receives a JSON message from the websocket connection.
func (ws *Websocket[Msg]) Receive(ctx context.Context) (Msg, error) {
	var msg Msg
	err := wsjson.Read(ctx, ws.conn, &msg)
	return msg, err
}

// Send sends a JSON message to the websocket connection.
func (ws *Websocket[Msg]) Send(ctx context.Context, msg Msg) error {
	return wsjson.Write(ctx, ws.conn, msg)
}

// Close closes the websocket connection with the given code and reason.
func (ws *Websocket[Msg]) Close(code websocket.StatusCode, reason string) error {
	return ws.conn.Close(code, reason)
}

// WS registers a typesafe websocket route on the application or group.
func WS[In any, Msg any](
	r Router,
	pattern string,
	handler WebsocketHandler[In, Msg],
	opts ...RouteOption,
) error {
	app := r.App()
	meta := defaultRouteMeta()
	if handler == nil {
		return errors.New("websocket handler must not be nil")
	}
	if err := bind.Validate[In](); err != nil {
		return err
	}

	for _, opt := range opts {
		opt(&meta)
	}
	if meta.openapiError != nil {
		return meta.openapiError
	}
	requestMediaTypes, err := normalizeMediaTypes(meta.requestMediaTypes)
	if err != nil {
		return err
	}
	if meta.openapi != nil && len(meta.openapi.Responses) == 0 {
		return errors.New("OpenAPI operation must define at least one response")
	}

	plan := newRequestPlan[In](app, requestMediaTypes)

	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		in, ok := plan.bindAndValidate(app, w, r, websocketHandshakeLabels)
		if !ok {
			return
		}

		// 3. Upgrade the connection.
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			// websocket.Accept handles the error response if it fails.
			return
		}
		closeCode := websocket.StatusInternalError
		closeReason := "unexpected disconnection"
		defer func() {
			_ = c.Close(closeCode, closeReason)
		}()

		ws := &Websocket[Msg]{conn: c}

		// 4. Call the user handler.
		if err := handler(r.Context(), in, ws); err != nil {
			if expectedWebsocketClose(err) {
				closeCode = websocket.CloseStatus(err)
				closeReason = ""
				return
			}
			app.observeError(r.Context(), err)
			return
		}
		closeCode = websocket.StatusNormalClosure
		closeReason = ""
	})

	route := meta.route(http.MethodGet, r.Prefix()+pattern, plan.schema, contract.Response{
		Kind: "upgrade", Status: http.StatusSwitchingProtocols,
	})
	return registerEndpoint(r, pattern, h, meta, route)
}

func expectedWebsocketClose(err error) bool {
	switch websocket.CloseStatus(err) {
	case websocket.StatusNormalClosure, websocket.StatusGoingAway:
		return true
	default:
		return false
	}
}
