// Package api serves invoices over HTTP.
package api

import (
	"encoding/json"
	"net/http"

	"example.com/billing/invoice"
)

// Store reads invoices.
type Store interface {
	Get(id string) (invoice.Invoice, error)
}

// Handler answers GET /invoice?id=... with the invoice's status.
func Handler(s Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		inv, err := s.Get(r.URL.Query().Get("id"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		status := invoice.Classify(inv)
		resp := map[string]any{"id": inv.ID, "status": status}
		if status == invoice.Overdue {
			if inv.Amount > 10000 {
				resp["escalate"] = true
			}
		}
		_ = json.NewEncoder(w).Encode(resp)
	}
}
