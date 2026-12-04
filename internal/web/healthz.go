package web

import (
	"encoding/json"
	"net/http"
)

type healthCheckResult struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

type healthResponse struct {
	Status string                       `json:"status"`
	Checks map[string]healthCheckResult `json:"checks,omitempty"`
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	s.healthMu.RLock()
	checks := append([]HealthCheck(nil), s.healthChecks...)
	s.healthMu.RUnlock()

	resp := healthResponse{Status: "ok"}
	status := http.StatusOK
	if len(checks) > 0 {
		resp.Checks = make(map[string]healthCheckResult, len(checks))
		for _, fn := range checks {
			name, ok, detail := fn()
			resp.Checks[name] = healthCheckResult{OK: ok, Detail: detail}
			if !ok {
				resp.Status = "degraded"
				status = http.StatusServiceUnavailable
			}
		}
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}
