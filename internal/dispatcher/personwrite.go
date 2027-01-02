// What the writes of a person on the web listener share: who asks, the body and
// the answer.

package dispatcher

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// webWrite is one request of a person that changes something.
type webWrite struct {
	w       http.ResponseWriter
	r       *http.Request
	reader  store.Reader
	account webauth.Account
}

// write signs the person of a write in. Every write of a person goes through it.
func (c *callers) write(w http.ResponseWriter, r *http.Request, verifier *webauth.Verifier) (webWrite, bool) {
	reader, account, ok := c.person(w, r, verifier)
	return webWrite{w: w, r: r, reader: reader, account: account}, ok
}

func (q webWrite) operator() bool { return slices.Contains(q.account.Roles, webauth.RoleOperator) }

func (q webWrite) refuse(status int, code string) {
	recordOf(q.r.Context()).set(func(r *record) { r.outcome = code })
	httpError(q.w, status, code)
}

// refuseValue refuses with the message of the check of the command.
func (q webWrite) refuseValue(err error) {
	recordOf(q.r.Context()).set(func(r *record) { r.outcome = protocol.RefusedInvalidValue })
	writeJSON(q.w, http.StatusBadRequest, map[string]string{
		"error": protocol.RefusedInvalidValue, "message": err.Error(),
	})
}

func (q webWrite) done(item string, answer any) {
	recordOf(q.r.Context()).set(func(r *record) { r.outcome, r.item = "ok", item })
	writeJSON(q.w, http.StatusOK, answer)
}

// decodeBody reads the body of a write, and answers when it cannot.
func decodeBody[T any](q webWrite, decode func([]byte) (T, error)) (T, bool) {
	return decodeBodyUpTo(q, protocol.MaxWriteBytes, decode)
}

// decodeBodyUpTo is decodeBody with a limit of the body.
func decodeBodyUpTo[T any](q webWrite, limit int64, decode func([]byte) (T, error)) (T, bool) {
	var zero T
	if kind, _, err := mime.ParseMediaType(q.r.Header.Get("Content-Type")); err != nil || kind != "application/json" {
		q.refuse(http.StatusUnsupportedMediaType, protocol.RefusedInvalid)
		return zero, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(q.w, q.r.Body, limit))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		q.refuse(http.StatusRequestEntityTooLarge, protocol.RefusedTooLarge)
		return zero, false
	}
	var request T
	if err == nil {
		request, err = decode(body)
	}
	if err != nil {
		q.refuse(http.StatusBadRequest, protocol.RefusedInvalid)
		return zero, false
	}
	return request, true
}
