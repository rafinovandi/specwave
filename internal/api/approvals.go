package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/santekno/specwave/internal/approval"
)

// DecisionPattern is the route of the decision endpoint, without its method
// (ARCHITECTURE §8 POST /v1/approvals/{id}/decision).
const DecisionPattern = "/v1/approvals/{id}/decision"

// maxDecisionBody bounds the decision request body.
const maxDecisionBody = 64 << 10

// maxRequestID bounds the {id} path segment; request ids are event ids.
const maxRequestID = 128

// decisionBody is the request body: {"outcome":"allow"} or
// {"outcome":"deny","message":"…"}.
type decisionBody struct {
	Outcome *string `json:"outcome"`
	Message *string `json:"message"`
}

// decisionHandler is POST /v1/approvals/{id}/decision, behind the token
// guard (FR-64, FR-65). It answers 200 {"ok":true} when the decision
// resolved the held request, 400 for a body that is not one allow or deny
// decision, 404 for an id the broker never held (or no broker), and 409 when
// the request was already decided, expired, or released. A request without
// the token never reaches it (401 from the guard), so it changes nothing.
type decisionHandler struct {
	approvals *approval.Broker
}

func (h decisionHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	outcome, message, ok := readDecision(r.Body)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	if h.approvals == nil || id == "" || len(id) > maxRequestID {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	switch err := h.approvals.Decide(id, outcome, message); {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case errors.Is(err, approval.ErrUnknown):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, approval.ErrResolved):
		writeError(w, http.StatusConflict, "conflict")
	default:
		writeError(w, http.StatusBadRequest, "bad request")
	}
}

// readDecision decodes one decision object: outcome required, message
// optional, no other field, nothing after the object.
func readDecision(body io.Reader) (approval.Outcome, string, bool) {
	data, err := io.ReadAll(io.LimitReader(body, maxDecisionBody+1))
	if err != nil || len(data) > maxDecisionBody {
		return "", "", false
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var b decisionBody
	if err := dec.Decode(&b); err != nil || b.Outcome == nil {
		return "", "", false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return "", "", false
	}
	msg := ""
	if b.Message != nil {
		msg = *b.Message
	}
	return approval.Outcome(*b.Outcome), msg, true
}
