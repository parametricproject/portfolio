package localhttp

import (
	"context"
	"encoding/json"
	"testing"

	"portfolio/frontend"
	"portfolio/internal/core"
	"portfolio/internal/storage"
)

func TestWorkspaceInkTransport(t *testing.T) {
	ctx := context.Background()
	db, owner, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := core.NewMenu(owner, db)
	p, err := m.CreateProject(ctx, "Ink tests")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := m.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s, code := New(host, m, frontend.Files())
	tokenReply := call(s, "POST", "/api/session", `{"code":"`+code+`"}`, "", origin)
	var session struct{ Token string }
	if json.Unmarshal(tokenReply.Body.Bytes(), &session) != nil || session.Token == "" {
		t.Fatal(tokenReply.Code)
	}
	const path = "/api/workspaces/ink"
	fields := map[string]any{"projectId": p.ID, "workspaceId": snap.Workspaces.Selected, "workspaceRevision": snap.Workspaces.Revision, "environmentRevision": snap.Environment.Revision}
	send := func(method, token, site string, want int) core.WorkspaceInk {
		t.Helper()
		data, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		w := call(s, method, path, string(data), token, site)
		if w.Code != want {
			t.Fatalf("%s %d: %s", method, w.Code, w.Body.String())
		}
		var got core.WorkspaceInk
		if want == 200 {
			if err = json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
		}
		return got
	}
	send("POST", "", origin, 401)
	send("POST", session.Token, "http://foreign", 403)
	initial := send("POST", session.Token, origin, 200)
	fields["action"] = "draw"
	fields["revision"] = initial.Revision
	fields["rect"] = core.Rect{X: 43, Y: 120, Width: 100, Height: 66}
	fields["draw"] = core.DrawContent{Kind: "rectangle", Stroke: "#778899", Width: 4, Opacity: 1}
	added := send("PUT", session.Token, origin, 200)
	if added.WorkspaceID != snap.Workspaces.Selected || len(added.Entries) != 1 || !added.CanUndo {
		t.Fatal(added)
	}
	send("PUT", session.Token, origin, 409)
	fields["revision"] = added.Revision
	fields["rect"] = core.Rect{Y: 1079, Width: 10, Height: 2}
	send("PUT", session.Token, origin, 400)
	fields["workspaceId"] = p.ID
	delete(fields, "rect")
	delete(fields, "draw")
	fields["action"] = "undo"
	send("PUT", session.Token, origin, 409)
	fields["workspaceId"] = snap.Workspaces.Selected
	undone := send("PUT", session.Token, origin, 200)
	if !undone.CanRedo || len(undone.Entries) != 0 {
		t.Fatal(undone)
	}
}
