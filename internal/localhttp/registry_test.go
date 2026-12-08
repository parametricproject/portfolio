package localhttp

import (
	"context"
	"encoding/json"
	"testing"

	"portfolio/frontend"
	"portfolio/internal/core"
	"portfolio/internal/storage"
)

func TestAuthenticatedRegistryWire(t *testing.T) {
	ctx := context.Background()
	store, id, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	server, code := New(host, core.NewMenu(id, store), frontend.Files())
	token := server.exchange(code)
	request := func(method, path string, input any, out any, want int) {
		t.Helper()
		var body []byte
		if input != nil {
			var err error
			body, err = json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
		}
		w := call(server, method, path, string(body), token, origin)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var sources []core.NativeSource
	request("POST", "/api/sources", map[string]any{"action": "domain", "name": "North", "key": "north"}, &sources, 200)
	domain := sources[0].ID
	request("POST", "/api/sources", map[string]any{"action": "entity", "domain": domain, "name": "Lab", "aliases": []string{"Laboratory", "Station"}}, &sources, 200)
	var page core.SourcePage
	request("POST", "/api/sources/search", map[string]any{"kind": "entity", "text": "north.lab"}, &page, 200)
	if len(page.Items) != 1 || page.Items[0].QualifiedID != "north.lab" || len(page.Items[0].Aliases) != 2 {
		t.Fatal(page)
	}
	entity := page.Items[0]
	request("POST", "/api/sources", map[string]any{"action": "entity", "domain": domain, "name": "Visit"}, &sources, 200)
	request("POST", "/api/sources/search", map[string]any{"kind": "entity", "qualifiedId": "north.visit"}, &page, 200)
	var edges core.EdgePage
	request("POST", "/api/sources/relationships", map[string]any{"action": "create", "sourceId": entity.ID, "targetId": page.Items[0].ID, "name": "visited", "sourceRevision": 1, "targetRevision": 1}, &edges, 200)
	if len(edges.Items) != 1 || edges.Items[0].TargetID != page.Items[0].ID {
		t.Fatal(edges)
	}
	request("POST", "/api/sources", map[string]any{"action": "import", "name": "specimen.bin", "data": "AAf/"}, &sources, 200)
	request("POST", "/api/sources/search", map[string]any{"kind": "managed", "text": "specimen"}, &page, 200)
	var copied core.NativeSource
	request("POST", "/api/sources/copy", map[string]any{"id": page.Items[0].ID, "revision": 1, "parentId": "", "name": "copy.bin"}, &copied, 200)
	var links core.LinkPage
	request("POST", "/api/sources/links", map[string]any{"action": "create", "context": "overlay", "targetId": copied.ID, "ownerId": "", "label": "Copy"}, &links, 200)
	if len(links.Items) != 1 || links.Items[0].TargetID != copied.ID {
		t.Fatal(links)
	}
	var timer core.Timer
	request("GET", "/api/timer", nil, &timer, 200)
	request("POST", "/api/timer", map[string]any{"action": "start", "revision": timer.Revision, "seconds": 60}, &timer, 200)
	if timer.State != "running" {
		t.Fatal(timer)
	}
	var other core.Profile
	request("POST", "/api/profiles", map[string]string{"name": "Other"}, &other, 200)
	var session struct{ Token string }
	request("POST", "/api/profile/switch", map[string]string{"id": other.ID}, &session, 200)
	request("POST", "/api/sources/search", map[string]string{"kind": "entity"}, nil, 401)
	token = session.Token
	request("POST", "/api/sources/search", map[string]string{"kind": "entity", "qualifiedId": "north.lab"}, &page, 200)
	if len(page.Items) != 0 {
		t.Fatal("leaked previous profile search result")
	}
	request("POST", "/api/sources/links", map[string]any{"action": "inspect", "targetId": copied.ID}, &links, 200)
	if len(links.Items) != 0 {
		t.Fatal("leaked previous profile reference")
	}
	request("GET", "/api/timer", nil, &timer, 200)
	if timer.State != "idle" {
		t.Fatal("leaked previous profile timer")
	}
}
