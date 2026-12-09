// quirebook-gateway — Owner-Isolated Multi-Tenant Gateway & Private Dashboard Portal
// for MAS-Quirebook on Bindu Sovereign AI Fabric.
//
// Security boundaries:
//   1. External users NEVER receive Bindu root credentials or direct access to /api/v1/messages/sql.
//   2. Every external user authenticates with a personal Bearer token stored ONLY as SHA-256 in owners.json.
//   3. POST /api/v1/ingest forcibly stamps owner_id, author_name, $group="quirebook-<owner>", and
//      namespaced session_id/project_id before publishing to Bindu's official mqtt_integration (bindu/in).
//   4. GET /api/v1/dashboard executes strictly server-side owner-filtered read-only SQL against
//      Bindu's official POST /api/v1/messages/sql — preventing cross-owner leaks AND protecting all
//      other Bindu solutions hosted on the same bindu-root.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/dtorreci/MAS-Quirebook/tools/pkg/scanner"
)

const sessionCookieName = "qb_owner_digest"

type GatewayServer struct {
	Store        *OwnerStore
	Backend      BinduBackend
	BinduUser    string
	PublicURL    string
	SecureCookie bool
}

func (g *GatewayServer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", g.handleHealth)
	mux.HandleFunc("/api/v1/auth/login", g.handleLogin)
	mux.HandleFunc("/api/v1/auth/logout", g.handleLogout)
	mux.HandleFunc("/api/v1/ingest", g.handleIngest)
	mux.HandleFunc("/api/v1/dashboard", g.handleDashboard)
	mux.HandleFunc("/", g.handlePortal)
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'")
		next.ServeHTTP(w, r)
	})
}

func (g *GatewayServer) resolveOwner(r *http.Request) (*OwnerConfig, bool) {
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		tok := strings.TrimSpace(auth[7:])
		return g.Store.Authenticate(tok)
	}
	if tok := strings.TrimSpace(r.Header.Get("X-Quirebook-Token")); tok != "" {
		return g.Store.Authenticate(tok)
	}
	if c, err := r.Cookie(sessionCookieName); err == nil && c != nil {
		return g.Store.AuthenticateDigest(c.Value)
	}
	return nil, false
}

func (g *GatewayServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"service": "quirebook-gateway",
		"time":    time.Now().UTC().Format(time.RFC3339),
	})
}

func (g *GatewayServer) handlePortal(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, portalHTML)
}

func (g *GatewayServer) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	var req struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid JSON body"})
		return
	}
	owner, ok := g.Store.Authenticate(req.Token)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "invalid owner token"})
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    owner.TokenSHA256,
		Path:     "/",
		HttpOnly: true,
		Secure:   g.SecureCookie,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   86400 * 7,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"owner_id":     owner.OwnerID,
		"display_name": owner.DisplayName,
	})
}

func (g *GatewayServer) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   g.SecureCookie,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (g *GatewayServer) handleIngest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	owner, ok := g.resolveOwner(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "missing or invalid owner token"})
		return
	}

	var batch scanner.IngestBatch
	dec := json.NewDecoder(io.LimitReader(r.Body, 8<<20)) // 8 MiB max upload
	if err := dec.Decode(&batch); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid ingest JSON: " + err.Error()})
		return
	}
	if len(batch.Sessions) > 1000 || len(batch.Audits) > 500 {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"ok": false, "error": "batch exceeds maximum allowed records"})
		return
	}

	envelopes, sessCount, auditCount, err := StampAndBuildEnvelopes(owner, g.BinduUser, &batch)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	published, err := g.Backend.PublishBatch(envelopes)
	if err != nil {
		log.Printf("[ingest] owner=%s publish failed after %d/%d: %v", owner.OwnerID, published, len(envelopes), err)
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok":                 false,
			"owner_id":           owner.OwnerID,
			"published_to_bindu": published,
			"error":              "failed to publish to Bindu: " + err.Error(),
		})
		return
	}

	log.Printf("[ingest] owner=%s sessions=%d audits=%d published=%d", owner.OwnerID, sessCount, auditCount, published)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"owner_id":           owner.OwnerID,
		"sessions_accepted":  sessCount,
		"audits_accepted":    auditCount,
		"published_to_bindu": published,
		"dashboard_url":      g.PublicURL,
	})
}

func (g *GatewayServer) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	owner, ok := g.resolveOwner(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "unauthorized"})
		return
	}
	payload, err := FetchOwnerDashboard(g.Backend, owner)
	if err != nil {
		log.Printf("[dashboard] owner=%s query failed: %v", owner.OwnerID, err)
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "failed to query Bindu: " + err.Error()})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, payload)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func main() {
	listenAddr := flag.String("listen", "127.0.0.1:8787", "Local HTTP listen address (expose via Cloudflare Tunnel or reverse proxy)")
	ownersPath := flag.String("owners", "./owners.json", "Path to owners.json registry (SHA-256 hashed tokens only)")
	binduMQTT := flag.String("bindu-mqtt", "127.0.0.1:1885", "Bindu mqtt_integration TLS address (host:port)")
	binduSQL := flag.String("bindu-sql", "https://127.0.0.1:8444/api/v1/messages/sql", "Bindu official read-only SQL endpoint URL")
	binduCA := flag.String("bindu-ca", "", "Path to Bindu Cluster Root CA certificate (.crt)")
	binduInsecure := flag.Bool("bindu-insecure", false, "Skip TLS verification when connecting to local loopback Bindu")
	publicURL := flag.String("public-url", "", "Public portal URL returned to CLI clients (e.g. https://quirebook.example.com)")
	secureCookie := flag.Bool("secure-cookie", true, "Set Secure flag on session cookie (set false only for local plain-HTTP dev)")
	hashTokenFlag := flag.String("hash-token", "", "Utility mode: print SHA-256 hex digest of a token and exit")
	flag.Parse()

	if *hashTokenFlag != "" {
		fmt.Println(HashToken(*hashTokenFlag))
		return
	}

	binduUser := strings.TrimSpace(os.Getenv("BINDU_AUTH_USER"))
	binduPass := strings.TrimSpace(os.Getenv("BINDU_AUTH_PASS"))
	if binduUser == "" || binduPass == "" {
		if combined := strings.TrimSpace(os.Getenv("BINDU_STUDIO_AUTH")); strings.Contains(combined, ":") {
			parts := strings.SplitN(combined, ":", 2)
			binduUser, binduPass = parts[0], parts[1]
		}
	}
	if binduUser == "" || binduPass == "" {
		log.Fatal("BINDU_AUTH_USER and BINDU_AUTH_PASS (or BINDU_STUDIO_AUTH=user:pass) environment variables are required")
	}

	store, err := LoadOwnerStore(*ownersPath)
	if err != nil {
		log.Fatalf("load owners failed: %v", err)
	}
	backend, err := NewLiveBinduBackend(*binduMQTT, *binduSQL, binduUser, binduPass, *binduCA, *binduInsecure)
	if err != nil {
		log.Fatalf("init Bindu backend failed: %v", err)
	}

	srv := &GatewayServer{
		Store:        store,
		Backend:      backend,
		BinduUser:    binduUser,
		PublicURL:    strings.TrimRight(*publicURL, "/"),
		SecureCookie: *secureCookie,
	}

	httpServer := &http.Server{
		Addr:              *listenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
	}

	log.Printf("MAS-Quirebook Owner-Isolated Gateway listening on http://%s (Bindu MQTT=%s, SQL=%s)",
		*listenAddr, *binduMQTT, *binduSQL)
	if err := httpServer.ListenAndServe(); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
