// Package handler is catalog's transport layer: parse the request, call the service layer,
// map the result to a response (docs/backend-plan.html §10.1).
package handler

import (
	"encoding/json"
	"net/http"
)

// Ping answers on the public API port; it proves routing reaches catalog, not that its
// dependencies are healthy — that is /readyz on the admin port.
func Ping(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"service": "catalog", "status": "ok"})
}
