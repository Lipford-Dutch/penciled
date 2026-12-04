package web

import (
	"encoding/json"
	"net/http"
)

// Health levels of one check and of /healthz as a whole.
const (
	HealthOK          = "ok"
	HealthDegraded    = "degraded"    // the site works, with reduced quality (say, stale calendar data)
	HealthUnavailable = "unavailable" // nothing can be booked
)

// StatusCheck reports the level of one named subsystem: HealthOK,
// HealthDegraded or HealthUnavailable.
type StatusCheck func() (name, level, detail string)

type healthCheckResult struct {
	OK     bool   `json:"ok"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type healthResponse struct {
	Status string                       `json:"status"`
	Checks map[string]healthCheckResult `json:"checks,omitempty"`
}

// RegisterStatusCheck adds a named check with levels that /healthz runs.
func (s *Server) RegisterStatusCheck(fn StatusCheck) {
	if fn == nil {
		return
	}
	s.healthMu.Lock()
	s.healthChecks = append(s.healthChecks, fn)
	s.healthMu.Unlock()
}

// RegisterHealthCheck adds a named pass/fail check; a failure counts as
// degraded.
func (s *Server) RegisterHealthCheck(fn HealthCheck) {
	if fn == nil {
		return
	}
	s.RegisterStatusCheck(func() (string, string, string) {
		name, ok, detail := fn()
		if ok {
			return name, HealthOK, detail
		}
		return name, HealthDegraded, detail
	})
}

// handleHealthz answers 200 while bookings can be taken, with "status" ok or
// degraded, and 503 with "unavailable" when any check says nothing can be
// booked.
func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	s.healthMu.RLock()
	checks := append([]StatusCheck(nil), s.healthChecks...)
	s.healthMu.RUnlock()

	resp := healthResponse{Status: HealthOK}
	if len(checks) > 0 {
		resp.Checks = make(map[string]healthCheckResult, len(checks))
		for _, fn := range checks {
			name, level, detail := fn()
			if level != HealthOK && level != HealthDegraded {
				level = HealthUnavailable
			}
			resp.Checks[name] = healthCheckResult{OK: level == HealthOK, Status: level, Detail: detail}
			if level == HealthUnavailable || (level == HealthDegraded && resp.Status == HealthOK) {
				resp.Status = level
			}
		}
	}
	status := http.StatusOK
	if resp.Status == HealthUnavailable {
		status = http.StatusServiceUnavailable
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}
