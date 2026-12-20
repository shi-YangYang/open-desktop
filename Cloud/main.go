// Open Desktop is a single-owner, in-memory pairing and ciphertext relay.
package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"spark-sharkode/internal/accesscode"
)

type gateway struct {
	admin            *console
	login            logins
	registry         directory
	accessPolicy     accessPolicy
	history          auditBook
	toViewer, toHost atomic.Uint64
	mu               sync.Mutex
	draining         bool
	inFlight         sync.WaitGroup
	owner            [32]byte
	starts           loginAttempts
	devices          map[string]*pairing
	requests         chan struct{}
}

func newGateway(key string) *gateway {
	return &gateway{login: logins{pending: map[[32]byte]*signIn{}, leases: map[[32]byte]*lease{}}, owner: sha256.Sum256([]byte(key)), starts: attemptsFor(key), devices: map[string]*pairing{}, requests: make(chan struct{}, 128)}
}

func (g *gateway) handler() http.Handler {
	mux := http.NewServeMux()
	g.downloadRoutes(mux)
	g.loginRoutes(mux)
	g.deviceRoutes(mux)
	if g.admin != nil {
		g.admin.routes(mux)
	}
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("POST /v1/enroll/start", g.begin)
	mux.HandleFunc("POST /v1/enroll/claim", g.claim)
	mux.HandleFunc("POST /v1/enroll/poll", g.wait)
	mux.HandleFunc("POST /v1/enroll/stop", g.revoke)
	mux.HandleFunc("GET /v1/preview/{device}/{session}/{role}", g.livePreview)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// Serialize admission with shutdown. The mutex is never held during
		// network IO, including long polls, file transfers and WebSocket traffic.
		g.mu.Lock()
		if g.draining {
			g.mu.Unlock()
			w.Header().Set("Retry-After", "5")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		g.inFlight.Add(1)
		g.mu.Unlock()
		defer g.inFlight.Done()
		defer g.history.flush()
		mux.ServeHTTP(w, r)
	})
}

// net/http does not own upgraded connections. Close both sides of every
// room and wake outstanding pairing polls before draining normal HTTP work.
func (g *gateway) shutdown(ctx context.Context, server *http.Server) error {
	g.mu.Lock()
	g.draining = true
	for _, p := range g.devices {
		g.remove(p)
	}
	g.mu.Unlock()
	g.history.flush()
	err := server.Shutdown(ctx)
	if err != nil {
		_ = server.Close()
	}
	// Let interrupted uploads remove temporary files and upgraded handlers
	// release their slots. Never let a stuck handler hang process shutdown.
	finished := make(chan struct{})
	go func() { g.inFlight.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(time.Second):
		return context.DeadlineExceeded
	}
	return err
}

func main() {
	key := os.Getenv("SPARK_SHARKODE_KEY")
	if !accesscode.Valid(key) {
		log.Fatal("SPARK_SHARKODE_KEY：" + accesscode.Requirement)
	}
	addr := os.Getenv("SPARK_SHARKODE_ADDR")
	if addr == "" {
		addr = "127.0.0.1:48700"
	}
	cert, k := os.Getenv("SPARK_SHARKODE_CERT"), os.Getenv("SPARK_SHARKODE_TLS_KEY")
	g := newGateway(key)
	if e := g.configureAdmin(os.Getenv("SPARK_SHARKODE_ADMIN_KEY"), os.Getenv("SPARK_SHARKODE_RELEASE_DIR")); e != nil {
		log.Fatal(e)
	}
	if g.admin != nil {
		log.Print("管理后台 /myadmin 已开启")
	}
	server := &http.Server{Addr: addr, Handler: g.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 18 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 16 << 10}
	log.Printf("Open Desktop / %s", addr)
	listen := server.ListenAndServe
	if cert != "" || k != "" {
		listen = func() error { return server.ListenAndServeTLS(cert, k) }
	} else {
		host, _, e := net.SplitHostPort(addr)
		if e != nil || !net.ParseIP(host).IsLoopback() {
			log.Fatal("plain HTTP requires a loopback address behind TLS")
		}
	}
	stopping, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- listen() }()
	var err error
	select {
	case err = <-done:
	case <-stopping.Done():
		stop()
		log.Print("正在停止中转服务，结束远控会话并等待在途请求")
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		if e := g.shutdown(ctx, server); e != nil {
			log.Printf("关闭超时，已中止剩余请求: %v", e)
		}
		cancel()
		err = <-done
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
