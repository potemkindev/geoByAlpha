package service

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// Serve runs the common HTTP server until the context is cancelled.
func Serve(ctx context.Context, addr string, index Index, timeout time.Duration) error {
	server := &http.Server{
		Addr:              addr,
		Handler:           NewHandler(index, timeout),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	errs := make(chan error, 1)
	go func() { errs <- server.ListenAndServe() }()

	var err error
	select {
	case err = <-errs:
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err = server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return err
		}
		err = <-errs
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
