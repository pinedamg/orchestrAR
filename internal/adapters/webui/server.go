package webui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/pinedamg/orchestrAR/internal/adapters/config"
)

const (
	DefaultAddr       = "127.0.0.1:4319"
	keepAliveInterval = 15 * time.Second
	debounceWindow    = 80 * time.Millisecond
)

// Options configures the embedded orchestrAR live web dashboard server.
type Options struct {
	Addr    string
	CWD     string
	DataDir string
}

// NewHandler constructs the HTTP mux serving embedded assets, /api/snapshot, and /api/stream (SSE).
func NewHandler(opts Options) http.Handler {
	assets := assetHandler()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		assets.ServeHTTP(w, r)
	})
	mux.HandleFunc("/api/snapshot", func(w http.ResponseWriter, r *http.Request) {
		snap := BuildSnapshot(opts.CWD, opts.DataDir, r.URL.Query())
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(snap)
	})
	mux.HandleFunc("/api/stream", func(w http.ResponseWriter, r *http.Request) {
		serveSSE(w, r, opts)
	})
	return mux
}

// Serve binds an HTTP listener, prints the local URL (and SSH forward hint),
// and gracefully shuts down when ctx is cancelled.
func Serve(ctx context.Context, opts Options, out io.Writer) error {
	addr := opts.Addr
	if addr == "" {
		addr = DefaultAddr
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	actualAddr := ln.Addr().String()
	_, port, _ := net.SplitHostPort(actualAddr)
	if out != nil {
		_, _ = fmt.Fprintf(out, "orchestrAR UI running at http://%s\n", actualAddr)
		if port != "" {
			_, _ = fmt.Fprintf(out, "Remote SSH tunnel: ssh -L %s:127.0.0.1:%s <host>\n", port, port)
		}
	}

	srv := &http.Server{
		Handler:           NewHandler(opts),
		ReadHeaderTimeout: 5 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		if sErr := srv.Serve(ln); sErr != nil && sErr != http.ErrServerClosed {
			errCh <- sErr
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		return nil
	case sErr := <-errCh:
		return sErr
	}
}

func serveSSE(w http.ResponseWriter, r *http.Request, opts Options) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	sendSnapshot := func() error {
		snap := BuildSnapshot(opts.CWD, opts.DataDir, r.URL.Query())
		raw, err := json.Marshal(snap)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", raw); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}

	dataDir := config.ResolvePluginDataDir(opts.DataDir)
	notifyCh, cleanup := watchDataDir(r.Context(), dataDir)
	defer cleanup()

	var debounce *time.Timer
	var debounceCh <-chan time.Time
	defer func() {
		if debounce != nil {
			debounce.Stop()
		}
	}()

	if err := sendSnapshot(); err != nil {
		return
	}

	keepAlive := time.NewTicker(keepAliveInterval)
	defer keepAlive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-notifyCh:
			if debounce == nil {
				debounce = time.NewTimer(debounceWindow)
				debounceCh = debounce.C
			} else {
				debounce.Reset(debounceWindow)
			}
		case <-debounceCh:
			debounce = nil
			debounceCh = nil
			if err := sendSnapshot(); err != nil {
				return
			}
		case <-keepAlive.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func watchDataDir(ctx context.Context, dataDir string) (chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return ch, func() {}
	}
	_ = os.MkdirAll(dataDir, 0o755)
	_ = w.Add(dataDir)
	stateDir := filepath.Join(dataDir, "state")
	if info, statErr := os.Stat(stateDir); statErr == nil && info.IsDir() {
		_ = w.Add(stateDir)
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-w.Events:
				if !ok {
					return
				}
				base := filepath.Base(ev.Name)
				if base == "events.cache.json" || base == "events.cache.json.tmp" {
					continue
				}
				select {
				case ch <- struct{}{}:
				default:
				}
			case _, ok := <-w.Errors:
				if !ok {
					return
				}
			}
		}
	}()
	return ch, func() { _ = w.Close() }
}
