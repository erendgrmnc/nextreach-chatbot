// Package httpapi exposes the REST + SSE surface (plan §3) and serves the
// embedded frontend from the same origin.
package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"nextreach/internal/orchestrator"
	"nextreach/internal/store"
)

// Server holds the wired dependencies.
type Server struct {
	store        *store.Store
	orchestrator *orchestrator.Orchestrator
	adminToken   string
	adminZone    *time.Location
	logger       *slog.Logger
	static       http.Handler
	trustProxy   bool
}

// Config is everything the HTTP layer needs.
type Config struct {
	Store        *store.Store
	Orchestrator *orchestrator.Orchestrator
	AdminToken   string
	AdminZone    *time.Location
	Logger       *slog.Logger
	Static       http.Handler
	// TrustProxy enables X-Forwarded-For resolution; set it only when a
	// trusted reverse proxy fronts the server.
	TrustProxy bool
}

// New builds the server.
func New(config Config) *Server {
	return &Server{
		store:        config.Store,
		orchestrator: config.Orchestrator,
		adminToken:   config.AdminToken,
		adminZone:    config.AdminZone,
		logger:       config.Logger,
		static:       config.Static,
		trustProxy:   config.TrustProxy,
	}
}

// Handler assembles the route table (Go 1.22 method + pattern routing - no
// router dependency, plan §2).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	chatLimiter := newRateLimiter()
	limitChat := func(handler http.HandlerFunc) http.Handler {
		return chatLimiter.middleware(s.clientIP, handler)
	}
	// A separate limiter keeps admin brute-force attempts from competing
	// with visitor traffic for the same quota.
	adminLimiter := newRateLimiter()
	limitAdmin := func(handler http.HandlerFunc) http.Handler {
		return adminLimiter.middleware(s.clientIP, s.requireAdmin(handler))
	}

	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/openapi.yaml", s.handleOpenAPISpec)
	mux.HandleFunc("GET /api/docs", s.handleAPIDocs)
	mux.Handle("POST /api/chat/sessions", limitChat(s.handleCreateSession))
	mux.Handle("GET /api/chat/sessions/{id}", limitChat(s.handleGetSession))
	mux.Handle("POST /api/chat/sessions/{id}/messages", limitChat(s.handleSendMessage))
	mux.Handle("POST /api/chat/sessions/{id}/finalize", limitChat(s.handleFallbackFinalize))

	mux.Handle("GET /api/admin/leads", limitAdmin(s.handleListLeads))
	mux.Handle("GET /api/admin/leads/{id}", limitAdmin(s.handleLeadDetail))
	mux.Handle("PATCH /api/admin/leads/{id}", limitAdmin(s.handleUpdateLead))
	mux.Handle("GET /api/admin/stats", limitAdmin(s.handleAdminStats))
	mux.Handle("GET /api/admin/entities/{id}", limitAdmin(s.handleEntityHistory))

	mux.Handle("/", s.static)

	return chain(mux, withRequestID, withRecovery(s.logger), withSecurityHeaders)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "db_unavailable", "database not reachable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// writeJSON sends a JSON body with the given status.
func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// writeError follows the plan §3 error shape: {"error": {"code", "message"}}.
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}
