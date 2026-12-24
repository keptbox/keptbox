package api

import (
	"context"
	"net/http"
)

// alarm says whether many files changed or went in a short time, not by the person's own hand (ADR 0070).
func (s *server) alarm(w http.ResponseWriter, r *http.Request) {
	a, err := s.Drive.Alarm(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"alarm": a})
}

// undoAlarm brings back what the warning spoke of, or says what that would be.
func (s *server) undoAlarm(w http.ResponseWriter, r *http.Request) {
	var in struct {
		To    int64 `json:"to"`
		Apply bool  `json:"apply"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.To <= 0 {
		writeError(w, http.StatusBadRequest, "bad_request", "to is the last change the warning spoke of")
		return
	}
	// Begun, it is finished, also with the client gone.
	plan, err := s.Drive.UndoAlarm(context.WithoutCancel(r.Context()), userFrom(r.Context()).ID, in.To, in.Apply)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// alarmSeen puts the warning away, up to the moment it spoke of.
func (s *server) alarmSeen(w http.ResponseWriter, r *http.Request) {
	var in struct {
		To int64 `json:"to"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.To <= 0 {
		writeError(w, http.StatusBadRequest, "bad_request", "to is the last change the warning spoke of")
		return
	}
	if err := s.Drive.AlarmSeen(r.Context(), userFrom(r.Context()).ID, in.To); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
