package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api"
)

// consentListenRetry is how often a router taking over in an overlap deploy tries the consent
// address again while the router before it still holds it. A consent is a person's browser
// waiting, so this is shorter than the metrics listener's.
const consentListenRetry = time.Second

// serveConsent serves the browser routes of a connector consent (api.ConsentRoutes), through
// handler, on an address of their own (consent_addr), until stop or handOver stops it. An empty
// address serves nothing: the routes are on the public listener only, where they are served
// either way until the router's routes move to this listener alone.
//
// overlap is whether a supervisor starts this router beside the one it replaces (listen_fd).
// The router taking over then finds the address held and keeps trying until the one before it
// hands it over when its drain starts. Without overlap handOver does nothing and stop ends it at
// exit. stop and handOver let the requests still running finish within grace; either may be
// called more than once, and after the other.
func serveConsent(addr string, handler http.Handler, overlap bool, grace time.Duration, logger *slog.Logger) (stop, handOver func()) {
	if addr == "" {
		return func() {}, func() {}
	}
	server := &http.Server{Addr: addr, Handler: api.ConsentRoutes(handler), ReadHeaderTimeout: readHeaderTimeout, IdleTimeout: idleTimeout}
	logger.Info("serving connector consents", "address", addr, "setting", "consent_addr")
	go func() {
		for {
			err := server.ListenAndServe()
			if errors.Is(err, http.ErrServerClosed) {
				return
			}
			logger.Warn("connector consents are not serving on their own address, trying again",
				"address", addr, "setting", "consent_addr", "error", err)
			time.Sleep(consentListenRetry)
		}
	}()
	var once sync.Once
	closeServer := func(handingOver bool) {
		once.Do(func() {
			if handingOver {
				logger.Info("stopped serving connector consents for the router taking over", "address", addr, "setting", "consent_addr")
			}
			ctx, cancel := context.WithTimeout(context.Background(), grace)
			defer cancel()
			if err := server.Shutdown(ctx); err != nil {
				logger.Warn("consents were still running when their listener closed", "error", err)
			}
		})
	}
	if !overlap {
		return func() { closeServer(false) }, func() {}
	}
	return func() { closeServer(false) }, func() { closeServer(true) }
}
