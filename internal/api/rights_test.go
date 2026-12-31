package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/L-K-M/Earnest/internal/service"
	"github.com/L-K-M/Earnest/internal/store/storetest"
)

// rightsPolicy is the reviewed access decision for one route or tool.
type rightsPolicy string

const (
	rightsPublic       rightsPolicy = "public"       // unauthenticated health/login/device endpoints
	rightsSession      rightsPolicy = "session"      // cookie session only
	rightsHuman        rightsPolicy = "human"        // session or app token, never an agent
	rightsAnyAgent     rightsPolicy = "any-agent"    // any authenticated caller, no scope check
	rightsRead         rightsPolicy = "entries:read" // entries:read token may read
	rightsAnnotations  rightsPolicy = "annotations"
	rightsPosition     rightsPolicy = "position"
	rightsState        rightsPolicy = "state"
	rightsNotify       rightsPolicy = "notify"
	rightsRevert       rightsPolicy = "revert"
	rightsPublicDevice rightsPolicy = "public-device"    // public, but authenticated agents are refused
	rightsAgentOnly    rightsPolicy = "agent-only-state" // triage is only for agents with state:write-human
)

// rightsDecisions is the explicit decision for every route the router
// registers. A new route must add its decision here or the rights test fails.
var rightsDecisions = map[string]rightsPolicy{
	"add-label":                rightsHuman,
	"agent-changes":            rightsHuman,
	"ask-feeds":                rightsHuman,
	"bootstrap-cursor":         rightsRead,
	"bootstrap-page":           rightsRead,
	"cancel-notification":      rightsNotify,
	"change-events":            rightsRead,
	"check-llm-model":          rightsHuman,
	"compile-rule":             rightsHuman,
	"create-brief":             rightsAnnotations,
	"create-folder":            rightsHuman,
	"create-label":             rightsHuman,
	"create-mute":              rightsHuman,
	"create-rule":              rightsHuman,
	"create-saved-search":      rightsHuman,
	"create-token":             rightsHuman,
	"create-watch-rule":        rightsHuman,
	"create-webhook":           rightsHuman,
	"delete-annotation":        rightsAnnotations,
	"delete-device":            rightsHuman,
	"delete-folder":            rightsHuman,
	"delete-label":             rightsHuman,
	"delete-mute":              rightsHuman,
	"delete-rule":              rightsHuman,
	"delete-saved-search":      rightsHuman,
	"delete-watch-rule":        rightsHuman,
	"delete-webhook":           rightsHuman,
	"device-approve":           rightsSession,
	"device-poll":              rightsPublicDevice,
	"device-start":             rightsPublicDevice,
	"disable-rule":             rightsHuman,
	"discover-llm-models":      rightsHuman,
	"dry-run-rule":             rightsHuman,
	"enable-rule":              rightsHuman,
	"entry-content":            rightsRead,
	"entry-content-url":        rightsRead,
	"entry-counts":             rightsRead,
	"entry-image":              rightsRead,
	"entry-thumbnail":          rightsRead,
	"export-opml":              rightsRead,
	"feed-health":              rightsRead,
	"feed-llm-consent":         rightsHuman,
	"front-page":               rightsRead,
	"generate-entry-summary":   rightsRead,
	"get-annotation":           rightsRead,
	"get-article-integrations": rightsHuman,
	"get-changes":              rightsRead,
	"get-entry":                rightsRead,
	"get-llm-settings":         rightsHuman,
	"get-me":                   rightsAnyAgent,
	"get-mute":                 rightsRead,
	"get-notification":         rightsHuman,
	"get-position":             rightsRead,
	"get-push-settings":        rightsHuman,
	"get-rule":                 rightsHuman,
	"get-saved-search":         rightsRead,
	"get-settings":             rightsHuman,
	"get-subscription":         rightsRead,
	"import-kept":              rightsHuman,
	"import-opml":              rightsHuman,
	"latest-edition":           rightsRead,
	"list-activity":            rightsRead,
	"list-agents":              rightsHuman,
	"list-annotations":         rightsRead,
	"list-devices":             rightsHuman,
	"list-entries":             rightsRead,
	"list-folders":             rightsRead,
	"list-labels":              rightsRead,
	"list-mutes":               rightsRead,
	"list-notifications":       rightsHuman,
	"list-positions":           rightsRead,
	"list-rules":               rightsHuman,
	"list-saved-searches":      rightsRead,
	"list-subscriptions":       rightsRead,
	"list-tokens":              rightsHuman,
	"list-watch-rules":         rightsHuman,
	"list-webhooks":            rightsHuman,
	"mute-agent":               rightsHuman,
	"patch-rule":               rightsHuman,
	"patch-subscription":       rightsHuman,
	"patch-webhook":            rightsHuman,
	"pipeline-status":          rightsRead,
	"put-annotation":           rightsAnnotations,
	"put-article-integration":  rightsHuman,
	"put-llm-settings":         rightsHuman,
	"put-position":             rightsPosition,
	"put-push-settings":        rightsHuman,
	"put-settings":             rightsHuman,
	"refresh-subscription":     rightsHuman,
	"register-device":          rightsHuman,
	"release-notifications":    rightsHuman,
	"remove-label":             rightsHuman,
	"rename-folder":            rightsHuman,
	"rename-label":             rightsHuman,
	"rename-saved-search":      rightsHuman,
	"revert-activity":          rightsRevert,
	"revert-triage":            rightsState,
	"revoke-token":             rightsHuman,
	"saved-search-entries":     rightsRead,
	"search":                   rightsRead,
	"send-article":             rightsHuman,
	"send-notification":        rightsNotify,
	"session-login":            rightsPublic,
	"session-logout":           rightsSession,
	"set-feed-llm-consent":     rightsHuman,
	"similar-entries":          rightsRead,
	"state-batch":              rightsState,
	"state-through":            rightsState,
	"subscribe":                rightsHuman,
	"subscription-icon":        rightsRead,
	"today-briefs":             rightsRead,
	"triage":                   rightsAgentOnly,
	"trigger-edition":          rightsHuman,
	"unmute-agent":             rightsHuman,
	"unsubscribe":              rightsHuman,
	"vapid-public-key":         rightsHuman,

	// Restore state is available only to the human who can release delivery.
	"notification-release-status": rightsHuman,
}

func (p rightsPolicy) allowsAgent(scope service.Scope) bool {
	switch p {
	case rightsAnyAgent:
		return true
	case rightsRead:
		return scope == service.ScopeEntriesRead
	case rightsAnnotations:
		return scope == service.ScopeAnnotationsWrite
	case rightsPosition:
		return scope == service.ScopePositionOwn
	case rightsState:
		return scope == service.ScopeStateWriteHuman
	case rightsNotify:
		return scope == service.ScopeNotifySend
	case rightsRevert:
		return scope == service.ScopeStateWriteHuman || scope == service.ScopeAnnotationsWrite || scope == service.ScopePositionOwn
	case rightsAgentOnly:
		return scope == service.ScopeStateWriteHuman
	}
	return false
}

func (p rightsPolicy) allowsHuman(appToken bool) bool {
	if p == rightsSession {
		return !appToken
	}
	if p == rightsAgentOnly {
		return false
	}
	return true
}

type rightsCredential struct {
	name       string
	creds      requestCredentials
	kind       string // none, human, app, session, agent, compat, expired
	scopes     []service.Scope
	expectDeny bool
}

func createRightsCredentials(t *testing.T, f *apiFixture) []rightsCredential {
	t.Helper()
	ctx := t.Context()
	app, err := f.auth.CreateToken(ctx, f.owner, service.TokenOptions{Kind: service.TokenApp, Name: "app", Audience: service.AudienceAPI, DailyBudget: 1})
	if err != nil {
		t.Fatal(err)
	}
	full, err := f.auth.CreateToken(ctx, f.owner, service.TokenOptions{Kind: service.TokenAgent, Name: "full", Audience: service.AudienceAPI, Scopes: service.AgentScopes, DailyBudget: 100})
	if err != nil {
		t.Fatal(err)
	}
	cred := []rightsCredential{
		{name: "none", creds: requestCredentials{}, kind: "none"},
		{name: "session", creds: f.session(), kind: "session"},
		{name: "app", creds: requestCredentials{bearer: app.Secret}, kind: "app"},
		{name: "agent-full", creds: requestCredentials{bearer: full.Secret}, kind: "agent", scopes: service.AgentScopes},
	}
	for _, scope := range service.AgentScopes {
		tok, err := f.auth.CreateToken(ctx, f.owner, service.TokenOptions{Kind: service.TokenAgent, Name: "agent-" + string(scope), Audience: service.AudienceAPI, Scopes: []service.Scope{scope}, DailyBudget: 100})
		if err != nil {
			t.Fatal(err)
		}
		cred = append(cred, rightsCredential{name: "agent-" + string(scope), creds: requestCredentials{bearer: tok.Secret}, kind: "agent", scopes: []service.Scope{scope}})
	}
	compatPassword, err := f.auth.SetCompatPassword(ctx, f.owner)
	if err != nil {
		t.Fatal(err)
	}
	compat, err := f.auth.CompatLogin(ctx, "reader", compatPassword, "rights-compat")
	if err != nil {
		t.Fatal(err)
	}
	cred = append(cred, rightsCredential{name: "compat", creds: requestCredentials{bearer: compat.Secret}, kind: "compat"})
	// Expired agent token.
	expired, err := f.auth.CreateToken(ctx, f.owner, service.TokenOptions{Kind: service.TokenAgent, Name: "expired", Audience: service.AudienceAPI, Scopes: service.AgentScopes, DailyBudget: 100})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Pool().Exec(ctx, "UPDATE tokens SET created_at=now()-interval '2 hours', expires_at=now()-interval '1 hour' WHERE id=$1", expired.Token.ID); err != nil {
		t.Fatal(err)
	}
	cred = append(cred, rightsCredential{name: "expired-token", creds: requestCredentials{bearer: expired.Secret}, kind: "expired"})
	// Expired session.
	oldSession, err := f.auth.CreateSession(ctx, f.owner, service.SessionStandard)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Pool().Exec(ctx, "UPDATE sessions SET created_at=now()-interval '2 days', expires_at=now()-interval '1 hour' WHERE id_hash=$1", hashSessionForTest(oldSession.ID)); err != nil {
		// Fall back to cookie-based expiry test: deleting the row also makes it invalid,
		// but we want an expired row, so use the service's exported helper only if available.
		t.Fatal(err)
	}
	cred = append(cred, rightsCredential{name: "expired-session", creds: requestCredentials{cookie: &http.Cookie{Name: "earnest_session", Value: oldSession.ID}, csrf: oldSession.CSRF}, kind: "expired-session"})
	return cred
}

// hashSessionForTest mirrors service.sessionHash through a throwaway login:
// session IDs are hashed with sha256 in the service, which this test package
// can compute directly.
func hashSessionForTest(id string) []byte {
	h := sha256.Sum256([]byte(id))
	return h[:]
}

func TestRouteRightsTable(t *testing.T) {
	doc, err := OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	var spec map[string]any
	if err := json.Unmarshal(doc, &spec); err != nil {
		t.Fatal(err)
	}
	paths, _ := spec["paths"].(map[string]any)
	components, _ := spec["components"].(map[string]any)
	schemas, _ := components["schemas"].(map[string]any)
	seen := map[string]bool{}
	type route struct {
		method, path, id string
		op               map[string]any
	}
	var routes []route
	for path, rawMethods := range paths {
		methods, _ := rawMethods.(map[string]any)
		for method, rawOp := range methods {
			if method != "get" && method != "post" && method != "put" && method != "patch" && method != "delete" {
				continue
			}
			op, _ := rawOp.(map[string]any)
			id, _ := op["operationId"].(string)
			if _, ok := rightsDecisions[id]; !ok {
				t.Errorf("route %s %s (%s) has no rights decision", strings.ToUpper(method), path, id)
			}
			seen[id] = true
			routes = append(routes, route{method: method, path: path, id: id, op: op})
		}
	}
	for id := range rightsDecisions {
		if !seen[id] {
			t.Errorf("rights decision %q has no route", id)
		}
	}
	if t.Failed() {
		return
	}
	template := storetest.NewTemplate(t)
	f := newAPIFixture(t, template)
	creds := createRightsCredentials(t, f)
	for _, rt := range routes {
		policy := rightsDecisions[rt.id]
		reqMethod, reqPath, reqBody := buildRightsRequest(rt.id, rt.method, rt.path, rt.op, schemas)
		for _, c := range creds {
			wantAllowed := rightsAllowed(policy, c)
			t.Run(rt.id+"/"+c.name, func(t *testing.T) {
				creds := c.creds
				if rt.id == "session-logout" && c.name == "session" {
					fresh, err := f.auth.CreateSession(t.Context(), f.owner, service.SessionStandard)
					if err != nil {
						t.Fatal(err)
					}
					creds = requestCredentials{cookie: &http.Cookie{Name: "session", Value: fresh.ID}, csrf: fresh.CSRF}
					creds.cookie.Name = "earnest_session"
				}
				rec := rightsDo(t, f, reqMethod, reqPath, reqBody, creds, rt.id == "change-events")
				gotAllowed := rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden
				if gotAllowed != wantAllowed {
					t.Fatalf("%s %s as %s: status=%d allowed=%v wantAllowed=%v body=%s", reqMethod, reqPath, c.name, rec.Code, gotAllowed, wantAllowed, rec.Body.String())
				}
			})
		}
	}
}

type rightsRaw struct {
	contentType string
	body        []byte
}

func buildRightsRequest(opID, method, path string, op, schemas map[string]any) (string, string, any) {
	query := []string{}
	pathRepl := map[string]string{}
	params, _ := op["parameters"].([]any)
	// Path examples whose schema carries no enum hint.
	staticPath := map[string]string{"kind": "subscriptions"}
	if strings.Contains(path, "/annotations/") {
		staticPath["kind"] = "note"
	}
	for _, raw := range params {
		p, _ := raw.(map[string]any)
		name, _ := p["name"].(string)
		in, _ := p["in"].(string)
		schema, _ := p["schema"].(map[string]any)
		value := sampleRightsValue(schema, schemas)
		text := fmt.Sprint(value)
		if in == "path" {
			if v, ok := staticPath[name]; ok && schema["enum"] == nil {
				text = v
			}
			switch name {
			case "id", "entry", "entry_id", "principal":
				text = "999999"
			}
			pathRepl[name] = text
			continue
		}
		if in == "query" && p["required"] == true {
			query = append(query, name+"="+urlQueryEscape(text))
		}
	}
	for name, value := range pathRepl {
		path = strings.ReplaceAll(path, "{"+name+"}", value)
	}
	if len(query) > 0 {
		path += "?" + strings.Join(query, "&")
	}
	var body any
	if method != "get" && method != "delete" && op["requestBody"] != nil {
		body = map[string]any{}
		if rb, ok := op["requestBody"].(map[string]any); ok {
			content, _ := rb["content"].(map[string]any)
			media, _ := content["application/json"].(map[string]any)
			if schema, ok := media["schema"].(map[string]any); ok {
				if value := sampleRightsValue(schema, schemas); value != nil {
					body = value
				}
			}
		}
	}
	switch opID {
	case "session-login":
		body = map[string]any{"username": "reader", "password": "password"}
	case "device-start":
		body = map[string]any{"client_name": "rights-test"}
	case "device-poll":
		body = map[string]any{"device_code": "not-a-real-device-code"}
	case "rename-folder":
		body = map[string]any{"name": "x", "op_id": "x"}
	case "import-opml":
		body = rightsRaw{contentType: "application/xml", body: []byte(`<?xml version="1.0"?><opml version="1.0"><body></body></opml>`)}
	case "import-kept":
		body = rightsRaw{contentType: "application/json", body: []byte(`{"items":[]}`)}
	}
	return strings.ToUpper(method), path, body
}

func sampleRightsValue(schema map[string]any, schemas map[string]any) any {
	if schema == nil {
		return "x"
	}
	if ref, ok := schema["$ref"].(string); ok {
		name := strings.TrimPrefix(ref, "#/components/schemas/")
		if resolved, ok := schemas[name].(map[string]any); ok {
			return sampleRightsValue(resolved, schemas)
		}
		return map[string]any{}
	}
	if enum, ok := schema["enum"].([]any); ok && len(enum) > 0 {
		return enum[0]
	}
	kind := ""
	switch v := schema["type"].(type) {
	case string:
		kind = v
	case []any:
		for _, candidate := range v {
			if text, ok := candidate.(string); ok && text != "null" {
				kind = text
				break
			}
		}
	}
	if kind == "" {
		if oneOf, ok := schema["oneOf"].([]any); ok && len(oneOf) > 0 {
			if first, ok := oneOf[0].(map[string]any); ok {
				return sampleRightsValue(first, schemas)
			}
		}
	}
	switch kind {
	case "object":
		out := map[string]any{}
		props, _ := schema["properties"].(map[string]any)
		required, _ := schema["required"].([]any)
		for _, raw := range required {
			name, _ := raw.(string)
			prop, _ := props[name].(map[string]any)
			out[name] = sampleRightsValue(prop, schemas)
		}
		return out
	case "array":
		items, _ := schema["items"].(map[string]any)
		if minimum, ok := schema["minItems"].(float64); ok && minimum > 0 {
			return []any{sampleRightsValue(items, schemas)}
		}
		return []any{}
	case "integer", "number":
		if minimum, ok := schema["minimum"].(float64); ok {
			return int64(minimum)
		}
		return int64(1)
	case "boolean":
		return false
	case "string":
		if schema["format"] == "date-time" {
			return "2026-01-01T00:00:00Z"
		}
		return "x"
	}
	return "x"
}

func urlQueryEscape(s string) string {
	r := strings.NewReplacer(":", "%3A", " ", "%20", "+", "%2B")
	return r.Replace(s)
}

type nonNilBody struct{}

func TestRouteRightsForeignObjects(t *testing.T) {
	doc, err := OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	var spec map[string]any
	if err := json.Unmarshal(doc, &spec); err != nil {
		t.Fatal(err)
	}
	paths, _ := spec["paths"].(map[string]any)
	components, _ := spec["components"].(map[string]any)
	schemas, _ := components["schemas"].(map[string]any)
	f := newAPIFixture(t, storetest.NewTemplate(t))
	ctx := t.Context()
	other, err := f.auth.CreateUser(ctx, "other", "other-password")
	if err != nil {
		t.Fatal(err)
	}
	otherSub, err := f.svc.Subscribe(ctx, other, "https://example.org/other-feed", service.SubscribeOptions{OpID: "other-setup"})
	if err != nil {
		t.Fatal(err)
	}
	otherEntries, err := f.svc.Entries(ctx, other, service.EntryFilter{View: service.ViewAll})
	if err != nil || len(otherEntries) == 0 {
		t.Fatalf("other entries: %v %v", otherEntries, err)
	}
	otherEntryID := otherEntries[0].ID
	otherFolder, err := f.svc.CreateFolder(ctx, other, "other-folder", "other-folder-op")
	if err != nil {
		t.Fatal(err)
	}
	otherLabel, err := f.svc.CreateLabel(ctx, other, "other-label", "other-label-op")
	if err != nil {
		t.Fatal(err)
	}
	otherMute, err := f.svc.CreateMute(ctx, other, service.MuteKeyword, "other-mute", "other-mute-op")
	if err != nil {
		t.Fatal(err)
	}
	otherSaved, err := f.svc.CreateSavedSearch(ctx, other, "other-search", "query", service.SearchFilter{})
	if err != nil {
		t.Fatal(err)
	}
	otherToken, err := f.auth.CreateToken(ctx, other, service.TokenOptions{Kind: service.TokenAgent, Name: "other-agent", Audience: service.AudienceAPI, Scopes: service.AgentScopes, DailyBudget: 1})
	if err != nil {
		t.Fatal(err)
	}
	otherWebhook, err := f.svc.CreateWebhook(ctx, other, service.WebhookInput{URL: "https://hooks.example/other", Events: []string{string(service.WebhookFeedFailing)}}, "other-webhook-op")
	if err != nil {
		t.Fatal(err)
	}
	session := f.session()
	for path, rawMethods := range paths {
		if !strings.Contains(path, "{id}") && !strings.Contains(path, "{entry_id}") {
			continue
		}
		methods, _ := rawMethods.(map[string]any)
		for method, rawOp := range methods {
			if method != "get" && method != "post" && method != "put" && method != "patch" && method != "delete" {
				continue
			}
			op, _ := rawOp.(map[string]any)
			id, _ := op["operationId"].(string)
			reqMethod, reqPath, reqBody := buildRightsRequest(id, method, path, op, schemas)
			foreign := foreignIDFor(path, otherEntryID, otherSub.ID, otherSub.FeedID, otherFolder.ID, otherLabel.ID, otherMute.ID, otherSaved.ID, otherToken.Token.ID, otherWebhook.ID, otherToken.Token.PrincipalID)
			if strings.Contains(path, "{id}") && strings.Contains(path, "{entry_id}") {
				reqPath = strings.Replace(reqPath, "999999", fmt.Sprint(otherLabel.ID), 1)
				reqPath = strings.Replace(reqPath, "999999", fmt.Sprint(otherEntryID), 1)
			} else {
				reqPath = strings.ReplaceAll(reqPath, "999999", foreign)
			}
			t.Run(id+"/foreign", func(t *testing.T) {
				rec := rightsDo(t, f, reqMethod, reqPath, reqBody, session, id == "change-events")
				if rec.Code >= 200 && rec.Code < 300 || rec.Code >= 500 {
					t.Fatalf("%s %s with another user's object: status=%d body=%s", reqMethod, reqPath, rec.Code, rec.Body.String())
				}
			})
		}
	}
}

func foreignIDFor(path string, entryID, subID, feedID, folderID, labelID, muteID, savedID, tokenID, webhookID, principalID int64) string {
	switch {
	case strings.HasPrefix(path, "/v1/entries/"):
		return fmt.Sprint(entryID)
	case strings.HasPrefix(path, "/v1/feeds/"):
		return fmt.Sprint(feedID)
	case strings.HasPrefix(path, "/v1/subscriptions/"):
		return fmt.Sprint(subID)
	case strings.HasPrefix(path, "/v1/folders/"):
		return fmt.Sprint(folderID)
	case strings.HasPrefix(path, "/v1/labels/"):
		return fmt.Sprint(labelID)
	case strings.HasPrefix(path, "/v1/mutes/"):
		return fmt.Sprint(muteID)
	case strings.HasPrefix(path, "/v1/saved-searches/"):
		return fmt.Sprint(savedID)
	case strings.HasPrefix(path, "/v1/tokens/"):
		return fmt.Sprint(tokenID)
	case strings.HasPrefix(path, "/v1/webhooks/"):
		return fmt.Sprint(webhookID)
	case strings.HasPrefix(path, "/v1/agents/"):
		return fmt.Sprint(principalID)
	default:
		return "999999"
	}
}

func rightsDo(t *testing.T, f *apiFixture, method, path string, body any, credentials requestCredentials, stream bool) *httptest.ResponseRecorder {
	t.Helper()
	var data []byte
	contentType := ""
	if raw, ok := body.(rightsRaw); ok {
		data = raw.body
		contentType = raw.contentType
		body = nonNilBody{}
	} else if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	timeout := 5 * time.Second
	if stream {
		timeout = 150 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	request := httptest.NewRequest(method, path, bytes.NewReader(data)).WithContext(ctx)
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	} else if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if credentials.cookie != nil {
		request.AddCookie(credentials.cookie)
	}
	if credentials.csrf != "" {
		request.Header.Set(csrfHeader, credentials.csrf)
	}
	if credentials.bearer != "" {
		request.Header.Set("Authorization", "Bearer "+credentials.bearer)
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, request)
	return rec
}

func rightsPath(path string) string {
	repl := strings.NewReplacer(
		"{id}", "1", "{entry}", "1", "{entry_id}", "1", "{principal}", "1",
		"{provider}", "karakeep", "{view}", "today",
	)
	out := repl.Replace(path)
	if strings.Contains(out, "/bootstrap/") {
		out = strings.Replace(out, "{kind}", "subscriptions", 1)
	}
	if strings.Contains(out, "/annotations/") {
		out = strings.Replace(out, "{kind}", "note", 1)
	}
	return out
}

func rightsAllowed(policy rightsPolicy, c rightsCredential) bool {
	switch c.kind {
	case "none":
		return policy == rightsPublic || policy == rightsPublicDevice
	case "compat", "expired":
		return false
	case "expired-session":
		return policy == rightsPublic || policy == rightsPublicDevice
	case "session":
		return policy == rightsPublic || policy == rightsPublicDevice || policy.allowsHuman(false)
	case "app":
		return policy == rightsPublic || policy == rightsPublicDevice || policy.allowsHuman(true)
	case "agent":
		if policy == rightsPublic {
			return true
		}
		if policy == rightsPublicDevice {
			return false
		}
		if policy == rightsHuman || policy == rightsSession {
			return false
		}
		for _, scope := range c.scopes {
			if policy.allowsAgent(scope) {
				return true
			}
		}
		return false
	}
	return false
}
