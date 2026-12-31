package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// viewBriefing is the agent briefing view MCP's advance_position uses; the
// entry views map onto it through apiValue.
const viewBriefing viewFilter = "briefing"

func validPositionView(v viewFilter) bool {
	return validView(v) || v == viewBriefing
}

// position shows or advances this principal's own resume anchor in one view.
// Without a seq it reads GET /v1/positions/{view}; with a seq it writes
// PUT /v1/positions/{view} under a fresh op_id for each invocation.
func (a *app) position(ctx context.Context, args []string) error {
	view := viewToday
	fs := newFlagSet("position")
	fs.StringVar((*string)(&view), "view", string(viewToday), "position view: today|later|kept|done|all|briefing")
	if err := parseFlags(fs, args, map[string]bool{"view": true}); err != nil {
		return usagef("usage: earnest position [--view v] [seq]")
	}
	if !validPositionView(view) {
		return usagef("invalid --view %q", string(view))
	}
	if fs.NArg() > 1 {
		return usagef("usage: earnest position [--view v] [seq]")
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	viewName := view.apiValue()
	if fs.NArg() == 0 {
		raw, err := c.get(ctx, "/v1/positions/"+url.PathEscape(viewName), nil)
		if err != nil {
			return err
		}
		return a.printPosition(raw)
	}
	seq, err := strconv.ParseUint(fs.Arg(0), 10, 64)
	if err != nil || seq > 1<<63-1 {
		return usagef("invalid seq %q", fs.Arg(0))
	}
	opID, err := newOpID()
	if err != nil {
		return err
	}
	raw, err := c.send(ctx, http.MethodPut, "/v1/positions/"+url.PathEscape(viewName), nil, map[string]any{"seq": seq, "op_id": opID})
	if err != nil {
		return err
	}
	return a.printPosition(raw)
}

func (a *app) printPosition(raw []byte) error {
	if a.json {
		return a.writeJSON(raw)
	}
	var pos position
	if err := decode(raw, &pos); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%s: seq %d (rev %d)\n", pos.View, pos.Seq, pos.Rev)
	return nil
}
