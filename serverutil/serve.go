// Package serverutil manages the lifecycle of HTTP servers.
package serverutil

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

// Serve runs srv on listener until serving stops or ctx is canceled.
// Cancellation drains requests for up to shutdownTimeout, then closes remaining
// connections and returns the shutdown error. A nonpositive timeout closes
// connections immediately. The caller remains responsible for hijacked connections.
func Serve(
	ctx context.Context,
	srv *http.Server,
	listener net.Listener,
	shutdownTimeout time.Duration,
) error {
	if ctx == nil {
		return errors.New("serverutil: Serve requires a non-nil context")
	}
	if srv == nil {
		return errors.New("serverutil: Serve requires a non-nil server")
	}
	if listener == nil {
		return errors.New("serverutil: Serve requires a non-nil listener")
	}

	served := make(chan error, 1)
	go func() {
		err := srv.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		served <- err
	}()

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}

	if shutdownTimeout <= 0 {
		_ = srv.Close()
		<-served
		return nil
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close()
		<-served
		return err
	}
	return <-served
}
