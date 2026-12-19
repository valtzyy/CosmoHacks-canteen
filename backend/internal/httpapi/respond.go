package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/apperr"
)

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError turns business errors into their HTTP status and code, and hides
// anything unexpected behind a generic 500 (the details go to the log).
func writeError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		log.Error("internal error", "method", r.Method, "path", r.URL.Path, "err", err)
		ae = apperr.New(http.StatusInternalServerError, "INTERNAL", "something went wrong")
	}
	var body errorBody
	body.Error.Code, body.Error.Message = ae.Code, ae.Message
	writeJSON(w, ae.Status, body)
}

// decode reads a JSON body of at most 64 KB.
func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
	if err := dec.Decode(v); err != nil {
		msg := "invalid JSON body"
		if errors.Is(err, io.EOF) {
			msg = "request body is empty"
		} else if s := err.Error(); strings.HasPrefix(s, "json: cannot unmarshal") {
			msg = "a field has the wrong type: " + strings.TrimPrefix(s, "json: ")
		}
		return apperr.Validation(msg)
	}
	return nil
}
