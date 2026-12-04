package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
)

type errorBody struct {
	Error string `json:"error"`
}

type scanner interface {
	Scan(dest ...any) error
}

// writeJSON sets the JSON content type and encodes v.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write response: %v", err)
	}
}

// writeError responds with {"error": msg}.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorBody{Error: msg})
}

// decodeJSON reads the request body and rejects unknown fields.
func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

// pathID reads a positive integer from the {id} path value.
func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}

// writeDBError maps unique and foreign-key failures to client errors.
func (s *Server) writeDBError(w http.ResponseWriter, err error) {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "UNIQUE constraint failed"):
		writeError(w, http.StatusConflict, "email already exists")
	case strings.Contains(msg, "FOREIGN KEY constraint failed"):
		writeError(w, http.StatusBadRequest, "user not found")
	default:
		log.Printf("database: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}
