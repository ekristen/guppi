// Package web is guppi's shift view in a browser: a page embedded in the binary,
// served on a loopback or tailnet address, that reads the daemon's control API
// through its unix socket. The daemon itself stays socket-only; this proxy is the
// only thing that listens on TCP. It passes pause and resume through only when
// told to.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

//go:embed assets
var assets embed.FS

// Options configure Handler.
type Options struct {
	// Socket is the daemon's control socket. Unused when API is set.
	Socket string
	// API serves /v1 in place of the socket: the demo's own store.
	API http.Handler
	// Writes passes pause and resume through to the daemon.
	Writes bool
	// Demo tells the page it shows a made-up shift.
	Demo bool
	// Hosts are the Host names answered besides loopback ones (Listen.Hosts).
	Hosts []string
}

// WriteHeader is the header a pause or resume must carry. A browser sends a custom
// header only after a CORS preflight, which this server never answers, so another
// site's page cannot post one.
const WriteHeader = "X-Guppi-Write"

// Handler serves the page and the API under /v1.
func Handler(o Options) http.Handler {
	api := o.API
	if api == nil {
		api = socketProxy(o.Socket)
	}
	sub, err := fs.Sub(assets, "assets")
	if err != nil {
		panic(err) // the embed holds assets/
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(sub))
	mux.HandleFunc("GET /config.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"writes": o.Writes, "demo": o.Demo})
	})
	mux.Handle("GET /v1/state", api)
	mux.Handle("GET /v1/events", api)
	write := func(w http.ResponseWriter, r *http.Request) {
		if !o.Writes {
			http.Error(w, "read-only: start guppi web with --allow-writes", http.StatusForbidden)
			return
		}
		if r.Header.Get(WriteHeader) == "" {
			http.Error(w, "missing "+WriteHeader, http.StatusForbidden)
			return
		}
		api.ServeHTTP(w, r)
	}
	mux.HandleFunc("POST /v1/pause", write)
	mux.HandleFunc("POST /v1/resume", write)
	return allowedHost(mux, o.Hosts)
}

// socketProxy forwards to the daemon's API on its unix socket. FlushInterval -1
// passes the event stream through as it comes.
func socketProxy(socket string) http.Handler {
	target := &url.URL{Scheme: "http", Host: "guppi"}
	p := httputil.NewSingleHostReverseProxy(target)
	p.Transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", socket)
	}}
	p.FlushInterval = -1
	p.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
		msg := "the guppi daemon isn't answering on " + socket
		if hint := SocketHint(socket); hint != "" {
			msg += "; " + hint
		} else {
			msg += " (" + err.Error() + "); start it with `guppi watch`"
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
	}
	return p
}

// isLoopback is whether a host or host:port names this machine's loopback.
func isLoopback(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Serve serves h on addr until ctx ends. It refuses an address neither on loopback
// nor the tailnet (ResolveListen gives one). ready, if set, is called with the
// address once it listens.
func Serve(ctx context.Context, addrs []string, h http.Handler, ready func(string)) error {
	var lns []net.Listener
	closeAll := func() {
		for _, ln := range lns {
			_ = ln.Close()
		}
	}
	for _, addr := range addrs {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			closeAll()
			return err
		}
		if host == "" || !isLoopback(host) && !isTailnet(host) {
			closeAll()
			return fmt.Errorf("%w: %q", ErrNotLocal, addr)
		}
		var lc net.ListenConfig
		ln, err := lc.Listen(ctx, "tcp", addr)
		if err != nil {
			closeAll()
			return err
		}
		lns = append(lns, ln)
	}
	if len(lns) == 0 {
		return errors.New("guppi web: no address to listen on")
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, len(lns))
	for _, ln := range lns {
		if ready != nil {
			ready(ln.Addr().String())
		}
		go func() { errc <- srv.Serve(ln) }()
	}
	select {
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
		return nil
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
