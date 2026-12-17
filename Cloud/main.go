// spark-sharkode is a single-owner, in-memory pairing and ciphertext relay.
package main

import (
	"crypto/sha256"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

type gateway struct {
	admin            *console
	login            logins
	toViewer, toHost atomic.Uint64
	mu               sync.Mutex
	owner            [32]byte
	devices          map[string]*pairing
	requests         chan struct{}
}

func newGateway(key string) *gateway {
	return &gateway{login: logins{pending: map[[32]byte]*signIn{}, leases: map[[32]byte]*lease{}}, owner: sha256.Sum256([]byte(key)), devices: map[string]*pairing{}, requests: make(chan struct{}, 128)}
}

func (g *gateway) handler() http.Handler {
	mux := http.NewServeMux()
	g.loginRoutes(mux)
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
		mux.ServeHTTP(w, r)
	})
}

func main() {
	key := os.Getenv("SPARK_SHARKODE_KEY")
	if len(key) < 32 {
		log.Fatal("set SPARK_SHARKODE_KEY to a random secret of at least 32 characters")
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
		log.Print("管理后台 /admin/ 已开启")
	}
	server := &http.Server{Addr: addr, Handler: g.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 18 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 16 << 10}
	log.Printf("spark-sharkode / %s", addr)
	var err error
	if cert != "" || k != "" {
		err = server.ListenAndServeTLS(cert, k)
	} else {
		host, _, e := net.SplitHostPort(addr)
		if e != nil || !net.ParseIP(host).IsLoopback() {
			log.Fatal("plain HTTP requires a loopback address behind TLS")
		}
		err = server.ListenAndServe()
	}
	if !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
