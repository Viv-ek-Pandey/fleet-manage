package platform

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
)

type App struct {
	config  Config
	db      *sql.DB
	logger  *slog.Logger
	handler *HTTPHandler
	server  *http.Server
}

func NewApp(ctx context.Context, config Config, logger *slog.Logger) (*App, error) {
	if logger == nil {
		return nil, fmt.Errorf("logger must not be nil")
	}
	db, err := OpenDatabase(ctx, config.DBPath)
	if err != nil {
		return nil, err
	}
	if err := ApplyMigrations(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("apply database migrations: %w", err)
	}

	handler := NewHandler(db, logger)
	return &App{
		config:  config,
		db:      db,
		logger:  logger,
		handler: handler,
		server:  &http.Server{Addr: config.HTTPAddr, Handler: handler},
	}, nil
}

func (a *App) Run(ctx context.Context) (runErr error) {
	defer func() {
		if err := a.db.Close(); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("close database: %w", err))
		}
	}()

	listener, err := net.Listen("tcp", a.config.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", a.config.HTTPAddr, err)
	}
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- a.server.Serve(listener)
	}()
	a.logger.Info("HTTP server listening", "address", listener.Addr().String())

	select {
	case <-ctx.Done():
		a.handler.SetDraining()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), a.config.ShutdownTimeout)
		defer cancel()
		if err := a.server.Shutdown(shutdownCtx); err != nil {
			a.logger.Error("HTTP server shutdown timed out", "error", err)
			_ = a.server.Close()
			return fmt.Errorf("shutdown HTTP server: %w", err)
		}
		return nil
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.handler.SetDraining()
			return fmt.Errorf("serve HTTP: %w", err)
		}
		return nil
	}
}

func (a *App) Handler() http.Handler {
	return a.handler
}

func (a *App) Database() *sql.DB {
	return a.db
}
