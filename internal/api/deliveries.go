package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
)

type delivery struct {
	ID          int64           `json:"id"`
	UserID      int64           `json:"user_id"`
	URL         string          `json:"url"`
	Subject     string          `json:"subject"`
	Payload     json.RawMessage `json:"payload"`
	Status      string          `json:"status"`
	Attempts    int             `json:"attempts"`
	LastError   string          `json:"last_error,omitempty"`
	CreatedAt   string          `json:"created_at"`
	DeliveredAt string          `json:"delivered_at,omitempty"`
}

// listDeliveries returns the newest delivery attempts, including the body that was sent.
func (s *Server) listDeliveries(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, user_id, url, subject, payload, status, attempts, last_error, created_at, delivered_at
		FROM deliveries
		ORDER BY id DESC
		LIMIT 50
	`)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	defer rows.Close()

	list := []delivery{}
	for rows.Next() {
		item, err := scanDelivery(rows)
		if err != nil {
			s.writeDBError(w, err)
			return
		}
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// scanDelivery reads one deliveries row. The payload is JSON when the stored text is JSON.
func scanDelivery(row scanner) (delivery, error) {
	var item delivery
	var payload string
	var lastError, deliveredAt sql.NullString
	err := row.Scan(
		&item.ID, &item.UserID, &item.URL, &item.Subject, &payload,
		&item.Status, &item.Attempts, &lastError, &item.CreatedAt, &deliveredAt,
	)
	if err != nil {
		return delivery{}, err
	}
	if json.Valid([]byte(payload)) {
		item.Payload = json.RawMessage(payload)
	} else {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return delivery{}, err
		}
		item.Payload = encoded
	}
	item.LastError = lastError.String
	item.DeliveredAt = deliveredAt.String
	return item, nil
}
