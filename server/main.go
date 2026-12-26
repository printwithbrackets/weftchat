// Command weftchat-server is the relay for the weftchat desktop client.
//
// It speaks the application protocol in protocol/PROTOCOL.md over a single
// encrypted weft-net UDP endpoint, persists users/channels/history in SQLite,
// and relays Opus voice frames between members of a voice channel without
// decoding them.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

var buildVersion = "0.1.0"

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.Lmsgprefix)
	log.SetPrefix("weftchat: ")

	cfg := loadConfig()
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		log.Fatalf("create data dir: %v", err)
	}

	store, err := OpenStore(filepath.Join(cfg.DataDir, "weftchat.db"))
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer store.Close()

	ident, err := LoadOrCreateIdentity(filepath.Join(cfg.DataDir, "server_ed25519.key"))
	if err != nil {
		log.Fatalf("load server identity: %v", err)
	}

	srv, err := NewServer(cfg, store, ident)
	if err != nil {
		log.Fatalf("start endpoint: %v", err)
	}

	fmt.Printf(`
  weftchat server %s
  ---------------------------------------------
  name        %s
  listening   %s:%d (UDP, encrypted weft-net)
  data        %s
  fingerprint %s
  health      %s/healthz
  ---------------------------------------------
  Pin the fingerprint above in your client on first connect.
  Press Ctrl+C to stop.
`, buildVersion, cfg.Name, cfg.Bind, cfg.Port, cfg.DataDir, ident.Fingerprint(), cfg.HealthAddr)

	go srv.Run()

	go func() {
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for range t.C {
			store.PurgeExpiredSessions()
		}
	}()

	if cfg.HealthAddr != "" {
		go serveHealth(cfg, srv, store)
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	log.Print("shutting down")
	srv.Close()
}

func serveHealth(cfg Config, srv *Server, store *Store) {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		users, peers := srv.Stats()
		total, _ := store.UserCount()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"name":         cfg.Name,
			"version":      buildVersion,
			"uptime_s":     int(time.Since(srv.start).Seconds()),
			"online_users": users,
			"peers":        peers,
			"accounts":     total,
		})
	})
	httpSrv := &http.Server{Addr: cfg.HealthAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Printf("health endpoint: %v", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}
