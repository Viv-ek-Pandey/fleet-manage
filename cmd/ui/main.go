package main

import (
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	uiembed "github.com/Viv-ek-Pandey/fleet-config-service/ui"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	addr := getenv("FLEET_UI_ADDR", ":8081")
	upstream := getenv("FLEET_API_UPSTREAM", "")

	mux := http.NewServeMux()
	static, err := fs.Sub(uiembed.Files, ".")
	if err != nil {
		logger.Error("load embedded UI", "error", err)
		os.Exit(1)
	}
	fileServer := http.FileServer(http.FS(static))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			clean := path.Clean(r.URL.Path)
			if clean == "." {
				clean = "/"
			}
			if file, err := static.Open(strings.TrimPrefix(clean, "/")); err == nil {
				_ = file.Close()
			} else {
				r.URL.Path = "/"
			}
		}
		fileServer.ServeHTTP(w, r)
	}))

	if upstream != "" {
		target, err := url.Parse(upstream)
		if err != nil {
			logger.Error("invalid API upstream", "error", err)
			os.Exit(1)
		}
		proxy := httputil.NewSingleHostReverseProxy(target)
		originalDirector := proxy.Director
		proxy.Director = func(r *http.Request) {
			originalDirector(r)
		}
		mux.Handle("/api/", proxy)
	}

	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		logger.Error("listen", "error", err)
		os.Exit(1)
	}
	logger.Info("UI server listening", "address", listener.Addr().String())
	if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
		logger.Error("serve", "error", err)
		os.Exit(1)
	}
}

func getenv(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
