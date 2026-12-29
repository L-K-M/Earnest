package service

import (
	"errors"
	"fmt"
	"strings"
)

// Sentinel errors every surface maps to its own wire form: HTTP
// problem types, Google Reader status codes, MCP tool errors.
var (
	ErrNotFound     = errors.New("not found")
	ErrUnauthorized = errors.New("unauthorized")  // no or bad credentials
	ErrForbidden    = errors.New("forbidden")     // authenticated, lacks a scope
	ErrInvalid      = errors.New("invalid input") // wrap with the field and reason
	ErrConflict     = errors.New("conflict")      // e.g. duplicate name
	ErrGone         = errors.New("gone")          // cursor past retention or old generation
	ErrRateLimited  = errors.New("rate limited")  // budgets; wrap with details
	ErrUnavailable  = errors.New("unavailable")   // dependency down; retry later
)

// domainErrors lists every sentinel so PublicDetail can strip their text.
var domainErrors = []error{ErrNotFound, ErrUnauthorized, ErrForbidden, ErrInvalid, ErrConflict, ErrGone, ErrRateLimited, ErrUnavailable}

// transactionPrefix marks store transaction wrappers in log output; it is
// internal and never belongs in an external message.
const transactionPrefix = "transaction: "

// PublicDetail renders an error for external surfaces (REST problem details,
// MCP tool errors, CLI output). Internal wrapper prefixes and the sentinel's
// own text are removed, leaving the actionable message; it returns "" when
// nothing but the sentinel remains.
func PublicDetail(err error) string {
	detail := err.Error()
	for strings.HasPrefix(detail, transactionPrefix) {
		detail = strings.TrimPrefix(detail, transactionPrefix)
	}
	for _, sentinel := range domainErrors {
		detail = strings.TrimSuffix(detail, ": "+sentinel.Error())
	}
	for _, sentinel := range domainErrors {
		if detail == sentinel.Error() {
			return ""
		}
	}
	return detail
}

// staleGeneration reports a triage request bound to an old database
// generation, as after a restore or rotation. The same request can never be
// retried under the old generation, so a fresh decision is needed.
func staleGeneration() error {
	return fmt.Errorf("stale database generation: the server's database was restored or its generation rotated, so this request cannot be retried; if it is still wanted, send a new request with a new operation id and the current generation (from GET /v1/bootstrap, or get_briefing over MCP): %w", ErrGone)
}

// staleNotificationGeneration is the notification variant: the earlier
// attempt may already have reached the transport even though its outcome is
// unknown after a restore or rotation.
func staleNotificationGeneration() error {
	return fmt.Errorf("stale database generation: the server's database was restored or its generation rotated, so this request cannot be retried; the earlier notification attempt may already have been delivered. If the notification is still wanted, send a new request with a new operation id and the current generation (from GET /v1/bootstrap, or get_briefing over MCP): %w", ErrGone)
}

// staleRevertGeneration reports a revert handle minted before a restore or
// rotation. The generation is carried by the handle itself, so fetching a
// current generation cannot make it valid again.
func staleRevertGeneration() error {
	return fmt.Errorf("revert handle dates from before a restore or generation rotation and can no longer be used: %w", ErrGone)
}
