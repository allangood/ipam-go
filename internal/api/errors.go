package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"ipam/internal/inventory"
)

type errorBody struct {
	Error    string   `json:"error"`
	Detail   string   `json:"detail,omitempty"`
	Step     string   `json:"step,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("writing response", "err", err)
	}
}

var okResp = map[string]bool{"ok": true}

func writeError(w http.ResponseWriter, err error) {
	var (
		ve *inventory.ValidationError
		ce *inventory.ConflictError
		cf *inventory.ConfirmError
		se *inventory.StepError
		ue *inventory.UnavailableError
	)
	switch {
	case errors.As(err, &cf):
		writeJSON(w, http.StatusUnprocessableEntity, errorBody{Error: "confirmation required", Warnings: cf.Warnings})
	case errors.As(err, &ve):
		writeJSON(w, http.StatusBadRequest, errorBody{Error: ve.Msg})
	case errors.As(err, &ce):
		writeJSON(w, http.StatusConflict, errorBody{Error: ce.Msg})
	case errors.Is(err, inventory.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody{Error: "not found"})
	case errors.As(err, &se):
		writeJSON(w, http.StatusBadGateway, errorBody{Error: se.Step + " failed", Detail: se.Err.Error(), Step: se.Step})
	case errors.As(err, &ue):
		writeJSON(w, http.StatusServiceUnavailable, errorBody{Error: ue.Msg})
	default:
		slog.Error("request failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: "internal error", Detail: err.Error()})
	}
}

// decode reads a JSON body of at most 1 MiB. An empty body leaves v unchanged.
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v)
	if err != nil && !errors.Is(err, io.EOF) {
		return &inventory.ValidationError{Msg: "invalid JSON body: " + err.Error()}
	}
	return nil
}
