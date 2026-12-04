package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"node-herder/utils"
	"time"
)

type ApiServer struct {
	httpServer    http.Server
	ctx           context.Context
	router        *Router
	shutdownHooks []func(context.Context) error
}

// AddShutdownHook registers an owned service to stop after the listener exits.
// Hooks must be added before Listen is called and run with a bounded context.
func (s *ApiServer) AddShutdownHook(hook func(context.Context) error) {
	if hook != nil {
		s.shutdownHooks = append(s.shutdownHooks, hook)
	}
}

func WithContext(ctx context.Context) func(s *ApiServer) {
	return func(s *ApiServer) { s.ctx = ctx }
}

func WithRouter(router *Router) func(s *ApiServer) {
	return func(s *ApiServer) { s.router = router }
}

func NewHttpServer(port int, opts ...func(s *ApiServer)) *ApiServer {

	api := &ApiServer{
		router: NewRouter(),
		ctx:    context.Background(),
	}

	for _, opt := range opts {
		opt(api)
	}

	api.httpServer = http.Server{
		Addr:              fmt.Sprintf(":%d", port),
		Handler:           api.router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	return api
}

// shutdownGrace bounds how long in-flight requests may run after cancellation before the
// listener is closed forcibly.
const shutdownGrace = 10 * time.Second

// Listen serves until cancellation or failure and returns listener errors after removing its watcher.
//
// On cancellation the server stops accepting connections and waits up to shutdownGrace for
// in-flight requests (spec 075 AC-24), then closes what remains. Shutdown hooks — which close
// stores those requests use — run only after that wait. Long-lived streams (WS, MCP SSE) are
// ended by their owners on the same context, so they do not hold the grace period open.
func (s *ApiServer) Listen() (result error) {
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, hook := range s.shutdownHooks {
			result = errors.Join(result, hook(ctx))
		}
	}()
	drained := make(chan struct{})
	stop := context.AfterFunc(s.ctx, func() {
		defer close(drained)
		ctx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
		defer cancel()
		if err := s.httpServer.Shutdown(ctx); err != nil {
			utils.LogWarnf("HTTP server did not drain within %s; closing remaining connections", shutdownGrace)
			_ = s.httpServer.Close()
		}
	})
	defer func() {
		// stop reports false once the shutdown callback has started; wait for it to finish
		// so hooks never close stores under a request that is still being served.
		if !stop() {
			<-drained
		}
	}()
	utils.LogInfof("HTTP Server Listening %s", s.httpServer.Addr)
	if err := s.httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		utils.LogErrorf("HTTP server failed: %v", err)
		return err
	}
	return nil
}
