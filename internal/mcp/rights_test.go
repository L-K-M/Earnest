package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/L-K-M/Earnest/internal/service"
	"github.com/L-K-M/Earnest/internal/store/storetest"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type toolPolicy string

const (
	toolRead        toolPolicy = "entries:read"
	toolAnnotations toolPolicy = "annotations:write"
	toolPosition    toolPolicy = "position:own"
	toolNotify      toolPolicy = "notify:send"
	toolState       toolPolicy = "state:write-human"
)

// toolDecisions is the reviewed scope decision for every MCP tool. A new
// tool must add its decision here or TestMCPRightsTable fails.
var toolDecisions = map[string]toolPolicy{
	"advance_position": toolPosition,
	"annotate":         toolAnnotations,
	"get_briefing":     toolRead,
	"list_entries":     toolRead,
	"list_feeds":       toolRead,
	"notify":           toolNotify,
	"read_entry":       toolRead,
	"revert":           toolState,
	"search":           toolRead,
	"triage":           toolState,
}

type toolCred struct {
	name   string
	token  string
	cookie string
	kind   string // agent, none, bad
	scope  []service.Scope
}

func toolArgs(name string, f *fixture) any {
	switch name {
	case "read_entry":
		return readArgs{EntryID: f.entryIDs[0]}
	case "search":
		return searchArgs{Query: "article"}
	case "advance_position":
		return positionArgs{View: "today", Seq: 1, OperationID: "rights-position"}
	case "annotate":
		return annotateArgs{EntryIDs: []int64{f.entryIDs[0]}, Kind: service.AnnotationNote, Value: "rights note", OperationID: "rights-note"}
	case "notify":
		return notifyArgs{OperationID: "rights-notify", Generation: f.generation, EntryIDs: []int64{f.entryIDs[0]}, Note: "rights", Category: service.NotificationAlert}
	case "triage":
		return triageArgs{OperationID: "rights-triage", Generation: f.generation, EntryIDs: []int64{f.entryIDs[0]}, Action: service.TriageSeen}
	case "revert":
		return revertArgs{OperationID: "rights-revert", Handle: "missing"}
	default:
		return map[string]any{}
	}
}

func TestMCPRightsTable(t *testing.T) {
	f := newFixture(t, storetest.NewTemplate(t))
	ctx := t.Context()
	// Enumerate the tools from the server registration.
	raw := rpc(t, f.handler, request(t, "tools/list", "", f.token, nil))
	var list sdk.ListToolsResult
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, tool := range list.Tools {
		if _, ok := toolDecisions[tool.Name]; !ok {
			t.Errorf("MCP tool %q has no rights decision", tool.Name)
		}
		seen[tool.Name] = true
	}
	for name := range toolDecisions {
		if !seen[name] {
			t.Errorf("MCP rights decision %q has no tool", name)
		}
	}
	if t.Failed() {
		return
	}
	creds := []toolCred{{name: "none", token: "", kind: "none"}}
	for _, scope := range service.AgentScopes {
		tok, err := f.auth.CreateToken(ctx, f.human, service.TokenOptions{Kind: service.TokenAgent, Name: "mcp-" + string(scope), Audience: service.AudienceMCP, Scopes: []service.Scope{scope}, DailyBudget: 100})
		if err != nil {
			t.Fatal(err)
		}
		creds = append(creds, toolCred{name: "agent-" + string(scope), token: tok.Secret, kind: "agent", scope: []service.Scope{scope}})
	}
	apiAgent, err := f.auth.CreateToken(ctx, f.human, service.TokenOptions{Kind: service.TokenAgent, Name: "api-agent", Audience: service.AudienceAPI, Scopes: service.AgentScopes, DailyBudget: 100})
	if err != nil {
		t.Fatal(err)
	}
	creds = append(creds, toolCred{name: "api-audience", token: apiAgent.Secret, kind: "bad"})
	app, err := f.auth.CreateToken(ctx, f.human, service.TokenOptions{Kind: service.TokenApp, Name: "app", Audience: service.AudienceAPI})
	if err != nil {
		t.Fatal(err)
	}
	creds = append(creds, toolCred{name: "app", token: app.Secret, kind: "bad"})
	compatPassword, err := f.auth.SetCompatPassword(ctx, f.human)
	if err != nil {
		t.Fatal(err)
	}
	compat, err := f.auth.CompatLogin(ctx, "reader", compatPassword, "mcp-compat")
	if err != nil {
		t.Fatal(err)
	}
	creds = append(creds, toolCred{name: "compat", token: compat.Secret, kind: "bad"})
	expired, err := f.auth.CreateToken(ctx, f.human, service.TokenOptions{Kind: service.TokenAgent, Name: "expired", Audience: service.AudienceMCP, Scopes: service.AgentScopes, DailyBudget: 100})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Pool().Exec(ctx, "UPDATE tokens SET created_at=now()-interval '2 hours', expires_at=now()-interval '1 hour' WHERE id=$1", expired.Token.ID); err != nil {
		t.Fatal(err)
	}
	creds = append(creds, toolCred{name: "expired", token: expired.Secret, kind: "bad"})
	session, err := f.auth.CreateSession(ctx, f.human, service.SessionStandard)
	if err != nil {
		t.Fatal(err)
	}
	creds = append(creds, toolCred{name: "session", cookie: "earnest_session=" + session.ID, kind: "bad"})

	for _, cred := range creds {
		for _, tool := range list.Tools {
			toolName := tool.Name
			policy := toolDecisions[toolName]
			t.Run(toolName+"/"+cred.name, func(t *testing.T) {
				r := request(t, "tools/call", toolName, cred.token, toolArgs(toolName, f))
				if cred.cookie != "" {
					r.Header.Set("Cookie", cred.cookie)
				}
				w := httptest.NewRecorder()
				f.handler.ServeHTTP(w, r)
				if cred.kind != "agent" {
					if w.Code != http.StatusUnauthorized {
						t.Fatalf("non-agent token got HTTP %d: %s", w.Code, w.Body.String())
					}
					return
				}
				if w.Code != http.StatusOK {
					t.Fatalf("agent token got HTTP %d: %s", w.Code, w.Body.String())
				}
				var envelope struct{ Result json.RawMessage }
				if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
					t.Fatal(err)
				}
				var result sdk.CallToolResult
				if err := json.Unmarshal(envelope.Result, &result); err != nil {
					t.Fatal(err)
				}
				text := ""
				for _, content := range result.Content {
					if tc, ok := content.(*sdk.TextContent); ok {
						text += tc.Text
					}
				}
				denied := result.IsError && refusedForRights(text)
				wantAllowed := slices.Contains(cred.scope, service.Scope(policy))
				if policy == toolNotify && cred.name == "agent-notify:urgent" {
					// notify:urgent alone does not include the send permission.
					wantAllowed = false
				}
				if denied == wantAllowed {
					t.Fatalf("tool %s as %s: denied=%v wantAllowed=%v result=%+v", toolName, cred.name, denied, wantAllowed, result)
				}
			})
		}
	}
}

// refusedForRights tells a refusal for missing rights from any other tool
// error. A refusal names the scope; whether the message also carries the word
// "forbidden" is a matter of wording and no part of the rights table.
func refusedForRights(text string) bool {
	text = strings.ToLower(text)
	for _, sign := range []string{"forbidden", "token lacks scope", "is human-only", "requires a human principal"} {
		if strings.Contains(text, sign) {
			return true
		}
	}
	return false
}

func TestMCPToolForeignEntryNotVisible(t *testing.T) {
	f := newFixture(t, storetest.NewTemplate(t))
	ctx := context.Background()
	other, err := f.auth.CreateUser(ctx, "other", "other-password")
	if err != nil {
		t.Fatal(err)
	}
	otherToken, err := f.auth.CreateToken(ctx, other, service.TokenOptions{Kind: service.TokenAgent, Name: "other", Audience: service.AudienceMCP, Scopes: service.AgentScopes, DailyBudget: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args any
	}{
		{"read_entry", readArgs{EntryID: f.entryIDs[0]}},
		{"annotate", annotateArgs{EntryIDs: []int64{f.entryIDs[0]}, Kind: service.AnnotationNote, Value: "x", OperationID: "other-note"}},
		{"notify", notifyArgs{OperationID: "other-notify", Generation: f.generation, EntryIDs: []int64{f.entryIDs[0]}, Note: "x", Category: service.NotificationAlert}},
		{"triage", triageArgs{OperationID: "other-triage", Generation: f.generation, EntryIDs: []int64{f.entryIDs[0]}, Action: service.TriageSeen}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := rpc(t, f.handler, request(t, "tools/call", tc.name, otherToken.Secret, tc.args))
			var result sdk.CallToolResult
			if err := json.Unmarshal(raw, &result); err != nil {
				t.Fatal(err)
			}
			text := ""
			for _, content := range result.Content {
				if tc, ok := content.(*sdk.TextContent); ok {
					text += tc.Text
				}
			}
			structured, _ := json.Marshal(result.StructuredContent)
			if !result.IsError && !strings.Contains(string(structured), `"status":"gone"`) && !strings.Contains(text, "not found") {
				t.Fatalf("foreign entry accepted: %s %s", text, structured)
			}
		})
	}
}
