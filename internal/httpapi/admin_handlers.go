package httpapi

import (
	"encoding/json"
	"net/http"

	"nextreach/internal/store"
)

// handleListLeads serves the triage table: Today by default, score desc,
// Junk hidden unless the tier filter asks for it (plan §7).
func (s *Server) handleListLeads(w http.ResponseWriter, r *http.Request) {
	filter := store.LeadFilter{
		Tier:      r.URL.Query().Get("tier"),
		TodayOnly: r.URL.Query().Get("date") != "all",
		Location:  s.adminZone,
	}
	leads, err := s.store.ListLeads(r.Context(), filter)
	if err != nil {
		s.logger.Error("list leads failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not list leads")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"leads": leads})
}

func (s *Server) handleLeadDetail(w http.ResponseWriter, r *http.Request) {
	detail, err := s.store.GetLeadDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "lead not found")
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleUpdateLead(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !store.ValidTicketStatus(body.Status) {
		writeError(w, http.StatusBadRequest, "invalid_status", "status must be new, in_review or closed")
		return
	}
	if err := s.store.UpdateLeadStatus(r.Context(), r.PathValue("id"), body.Status); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "lead not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": body.Status})
}
