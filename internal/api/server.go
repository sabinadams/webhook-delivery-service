package api

import (
	"database/sql"
	"net/http"
)

// Server serves the app HTTP API.
type Server struct {
	db *sql.DB
}

// NewServer returns a handler for user and webhook CRUD.
func NewServer(db *sql.DB) http.Handler {
	s := &Server{db: db}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("POST /users", s.createUser)
	mux.HandleFunc("GET /users", s.listUsers)
	mux.HandleFunc("GET /users/{id}", s.getUser)
	mux.HandleFunc("PUT /users/{id}", s.updateUser)
	mux.HandleFunc("DELETE /users/{id}", s.deleteUser)
	mux.HandleFunc("POST /webhooks", s.createWebhook)
	mux.HandleFunc("GET /webhooks", s.listWebhooks)
	mux.HandleFunc("GET /webhooks/{id}", s.getWebhook)
	mux.HandleFunc("PUT /webhooks/{id}", s.updateWebhook)
	mux.HandleFunc("DELETE /webhooks/{id}", s.deleteWebhook)
	mux.HandleFunc("GET /deliveries", s.listDeliveries)
	return mux
}

// health reports that the process is serving requests.
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
