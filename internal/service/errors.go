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

// staleGeneration reports a request bound to an old database generation, as
// after a restore or rotation. Callers should tell the actor where to get a
// fresh generation and to keep the same operation id on the retry.
func staleGeneration() error {
	return fmt.Errorf("stale database generation: fetch the current generation (GET /v1/bootstrap, or get_briefing over MCP) and retry with the same operation id: %w", ErrGone)
}
