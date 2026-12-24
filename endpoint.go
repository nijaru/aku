package aku

import (
	"net/http"
	"slices"
)

// endpoint is one registration recorded in the endpoint table. Registration
// only appends to the table; the live mux is materialized from it on first
// use by ServeHTTP, or once and frozen by Build.
type endpoint struct {
	pattern string // full "METHOD /path" pattern
	handler http.Handler
	route   *Route // nil for HandleHTTP, static, and docs registrations
}

// Build materializes the endpoint table into a mux wrapped with the global
// middleware and freezes registration. It is idempotent and is called by
// Serve and Run. ServeHTTP also materializes the table, but without
// freezing, so caller-owned http.Server composition can keep registering
// after an earlier probe.
func (a *App) Build() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.built {
		return nil
	}
	if err := a.materializeLocked(); err != nil {
		return err
	}
	a.built = true
	return nil
}

// handler returns the live handler, materializing the endpoint table when
// it has changed. The steady-state path takes only a read lock.
func (a *App) handler() (http.Handler, error) {
	a.mu.RLock()
	if !a.dirty && a.liveHandler != nil {
		h := a.liveHandler
		a.mu.RUnlock()
		return h, nil
	}
	a.mu.RUnlock()

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.dirty || a.liveHandler == nil {
		if err := a.materializeLocked(); err != nil {
			return nil, err
		}
	}
	return a.liveHandler, nil
}

// materializeLocked rebuilds the live handler from the endpoint table.
// Callers must hold a.mu.
func (a *App) materializeLocked() error {
	mux := http.NewServeMux()
	for _, ep := range a.endpoints {
		if err := registerMuxHandler(mux, ep.pattern, ep.handler); err != nil {
			return err
		}
	}
	a.mux = mux
	a.liveHandler = wrapHandler(mux, slices.Clone(a.middleware))
	a.dirty = false
	return nil
}

// markDirty records that the endpoint table or global middleware changed
// since the live handler was materialized. Callers must hold a.mu.
func (a *App) markDirty() { a.dirty = true }

// routeSnapshots returns clones of the documented routes in registration
// order. Callers must hold at least a read lock.
func (a *App) routeSnapshots() []*Route {
	routes := make([]*Route, 0, len(a.endpoints))
	for _, ep := range a.endpoints {
		if ep.route != nil {
			routes = append(routes, cloneRoute(ep.route))
		}
	}
	return routes
}
