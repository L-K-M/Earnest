package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	ErrAuthorizationPending = errors.New("authorization_pending")
	ErrSlowDown             = errors.New("slow_down")
	ErrAccessDenied         = errors.New("access_denied")
	ErrExpiredToken         = errors.New("expired_token")
)

const deviceLifetime = 10 * time.Minute
const deviceInterval = 5
const userCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// maxDeviceClientName bounds the client name a start stores. The start
// endpoint is public, so an unbounded name would let an unauthenticated caller
// fill device_codes with megabytes per request.
const maxDeviceClientName = 200

// Device starts are public and unauthenticated, so they are capped per client
// key. The cap is generous for a household and small enough that a flood
// cannot grow the device_codes table without bound.
const deviceStartLimit = 10
const deviceStartWindow = 15 * time.Minute

// Polling is public too; a valid code is already paced by slow_down, and this
// cap bounds floods of unknown codes doing one lookup each. The limit is far
// above what a household of polling devices needs.
const devicePollLimit = 600
const devicePollWindow = 15 * time.Minute

// DeviceCodeRetention is how long an expired device_codes row survives before
// the retention sweep deletes it. Codes live deviceLifetime, so the margin
// only bounds table growth; the sweep runs at startup and daily.
const DeviceCodeRetention = 24 * time.Hour

// DeviceAuthorization gives a native client its codes and polling parameters.
type DeviceAuthorization struct {
	DeviceCode      string
	UserCode        string
	VerificationURI string
	Interval        time.Duration
	ExpiresAt       time.Time
}

// throttleKey counts calls under namespace+clientKey in the shared attempt
// map and reports whether the limit is exceeded. Each public endpoint uses
// its own namespace, so device starts, polls and logins never count against
// each other.
func (a *Auth) throttleKey(namespace, clientKey string, limit int, window time.Duration) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	for key, v := range a.attempts {
		if !now.Before(v.until) {
			delete(a.attempts, key)
		}
	}
	key := namespace + clientKey
	v := a.attempts[key]
	if v.until.IsZero() {
		v.until = now.Add(window)
	}
	v.count++
	a.attempts[key] = v
	return v.count > limit
}

// throttleDevice caps device authorization starts per client key.
func (a *Auth) throttleDevice(clientKey string) bool {
	return a.throttleKey("d:", clientKey, deviceStartLimit, deviceStartWindow)
}

// throttlePoll caps device polls per client key.
func (a *Auth) throttlePoll(clientKey string) bool {
	return a.throttleKey("p:", clientKey, devicePollLimit, devicePollWindow)
}

// StartDeviceAuth begins a device authorization request. clientKey is the
// caller's address (or another stable client identifier); an empty key skips
// the per-client cap, which only tests and in-process callers use. Callers
// behind one NAT gateway share a single bucket; behind a reverse proxy, the
// API keys clients through EARNEST_TRUSTED_PROXIES like login attempts.
func (a *Auth) StartDeviceAuth(ctx context.Context, clientName, clientKey string) (DeviceAuthorization, error) {
	if strings.TrimSpace(clientName) == "" || len(clientName) > maxDeviceClientName {
		return DeviceAuthorization{}, fmt.Errorf("client name: %w", ErrInvalid)
	}
	if clientKey != "" && a.throttleDevice(clientKey) {
		return DeviceAuthorization{}, ErrRateLimited
	}
	code, err := makeSecret("")
	if err != nil {
		return DeviceAuthorization{}, err
	}
	var b strings.Builder
	for i := 0; i < 8; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(userCodeAlphabet))))
		if err != nil {
			return DeviceAuthorization{}, fmt.Errorf("generate user code: %w", err)
		}
		b.WriteByte(userCodeAlphabet[n.Int64()])
	}
	raw := b.String()
	now := a.now()
	expiry := now.Add(deviceLifetime)
	_, err = a.db.Pool().Exec(ctx, "INSERT INTO device_codes (device_code_hash,user_code_hash,client_id,created_at,expires_at) VALUES ($1,$2,$3,$4,$5)", hashSecret(code), hashSecret(raw), clientName, now, expiry)
	if err != nil {
		return DeviceAuthorization{}, fmt.Errorf("start device authorization: %w", err)
	}
	return DeviceAuthorization{DeviceCode: code, UserCode: raw[:4] + "-" + raw[4:], VerificationURI: "/device", Interval: deviceInterval * time.Second, ExpiresAt: expiry}, nil
}

// ApproveDevice associates a pending code with a logged-in human.
func (a *Auth) ApproveDevice(ctx context.Context, actor Actor, userCode string) error {
	if actor.Kind != PrincipalHuman || actor.Via != CredentialSession {
		return ErrForbidden
	}
	code := strings.ToUpper(strings.ReplaceAll(userCode, "-", ""))
	if len(code) != 8 {
		return ErrInvalid
	}
	tag, err := a.db.Pool().Exec(ctx, "UPDATE device_codes SET status='approved',principal_id=$2 WHERE user_code_hash=$1 AND status='pending' AND expires_at>$3 AND EXISTS (SELECT 1 FROM principals WHERE id=$2 AND user_id=$4 AND kind='human')", hashSecret(code), actor.PrincipalID, a.now(), actor.UserID)
	if err != nil {
		return fmt.Errorf("approve device: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// PollDevice returns a token once, or the RFC 8628 polling status. clientKey
// is the caller's address; an empty key skips the per-client cap, which only
// tests and in-process callers use.
func (a *Auth) PollDevice(ctx context.Context, deviceCode, clientKey string) (TokenSecret, error) {
	if clientKey != "" && a.throttlePoll(clientKey) {
		return TokenSecret{}, ErrRateLimited
	}
	var result TokenSecret
	var statusErr error
	err := a.db.WithTx(ctx, func(tx pgx.Tx) error {
		var status, client string
		var principal *int64
		var expires time.Time
		var last *time.Time
		var interval int
		err := tx.QueryRow(ctx, "SELECT status,client_id,principal_id,expires_at,last_polled_at,poll_interval_seconds FROM device_codes WHERE device_code_hash=$1 FOR UPDATE", hashSecret(deviceCode)).Scan(&status, &client, &principal, &expires, &last, &interval)
		if errors.Is(err, pgx.ErrNoRows) {
			statusErr = ErrExpiredToken
			return nil
		}
		if err != nil {
			return fmt.Errorf("find device code: %w", err)
		}
		now := a.now()
		if !now.Before(expires) || status == "consumed" {
			statusErr = ErrExpiredToken
			return nil
		}
		if status == "denied" {
			statusErr = ErrAccessDenied
			return nil
		}
		if last != nil && now.Before(last.Add(time.Duration(interval)*time.Second)) {
			_, err = tx.Exec(ctx, "UPDATE device_codes SET last_polled_at=$2,poll_interval_seconds=poll_interval_seconds+5 WHERE device_code_hash=$1", hashSecret(deviceCode), now)
			if err != nil {
				return fmt.Errorf("slow polling: %w", err)
			}
			statusErr = ErrSlowDown
			return nil
		}
		if status == "pending" {
			_, err = tx.Exec(ctx, "UPDATE device_codes SET last_polled_at=$2 WHERE device_code_hash=$1", hashSecret(deviceCode), now)
			if err != nil {
				return fmt.Errorf("record polling: %w", err)
			}
			statusErr = ErrAuthorizationPending
			return nil
		}
		if status != "approved" || principal == nil {
			return fmt.Errorf("invalid device state: %w", ErrInvalid)
		}
		secret, err := makeSecret("earnest_app_")
		if err != nil {
			return err
		}
		tok := Token{PrincipalID: *principal, Name: client, Kind: TokenApp, Audience: AudienceAPI, Scopes: append([]Scope(nil), HumanScopes...), CreatedAt: now, DailyBudget: 3}
		err = tx.QueryRow(ctx, "INSERT INTO tokens (principal_id,name,token_hash,kind,audience,scopes,created_at) VALUES ($1,$2,$3,'app','api',$4,$5) RETURNING id", tok.PrincipalID, tok.Name, hashSecret(secret), scopeStrings(tok.Scopes), now).Scan(&tok.ID)
		if err != nil {
			return fmt.Errorf("issue device token: %w", err)
		}
		_, err = tx.Exec(ctx, "UPDATE device_codes SET status='consumed',last_polled_at=$2 WHERE device_code_hash=$1", hashSecret(deviceCode), now)
		if err != nil {
			return fmt.Errorf("consume device code: %w", err)
		}
		result = TokenSecret{Token: tok, Secret: secret}
		return nil
	})
	if err != nil {
		return TokenSecret{}, err
	}
	if statusErr != nil {
		return TokenSecret{}, statusErr
	}
	return result, nil
}

// PruneExpiredDeviceCodes deletes device authorization rows whose expiry is
// more than retention in the past. The start endpoint writes these rows
// without authentication, so expired rows must not accumulate forever.
func (a *Auth) PruneExpiredDeviceCodes(ctx context.Context, retention time.Duration) (int64, error) {
	if retention < 0 {
		return 0, fmt.Errorf("retention: %w", ErrInvalid)
	}
	tag, err := a.db.Pool().Exec(ctx, "DELETE FROM device_codes WHERE expires_at < $1", a.now().Add(-retention))
	if err != nil {
		return 0, fmt.Errorf("prune device codes: %w", err)
	}
	return tag.RowsAffected(), nil
}
