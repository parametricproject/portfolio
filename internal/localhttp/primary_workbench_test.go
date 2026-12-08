// SPDX-License-Identifier: Apache-2.0
package localhttp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"portfolio/internal/calc"
	"portfolio/internal/core"
	"portfolio/internal/primary"
	"portfolio/internal/storage"
)

const wbOrigin = "https://portfolio.home"
const wbFocus = "/api/v1/focus/"

type wbClient struct {
	api     http.Handler
	login   primary.Login
	context core.ClientContext
	scope   map[string]any
	nextKey int
}

func (c *wbClient) request(t *testing.T, method, path string, fields map[string]any) *http.Request {
	t.Helper()
	if strings.HasPrefix(path, wbFocus) || path == "/api/workspaces/ink" {
		scoped := maps.Clone(c.scope)
		maps.Copy(scoped, fields)
		fields = scoped
	}
	var data []byte
	var err error
	if fields != nil {
		data, err = json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, wbOrigin+path, bytes.NewReader(data))
	r.AddCookie(&http.Cookie{Name: primaryCookie, Value: c.login.Token})
	r.Header.Set("Origin", wbOrigin)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Portfolio-CSRF", c.login.CSRF)
	r.Header.Set("X-Portfolio-Context", c.context.ContextID)
	r.Header.Set("X-Portfolio-Profile", c.context.ProfileID)
	r.Header.Set("X-Portfolio-Generation", c.context.Generation)
	r.Header.Set("X-Portfolio-Cursor", "0")
	c.nextKey++
	r.Header.Set("Idempotency-Key", fmt.Sprintf("00000000-0000-4000-8000-%012x", c.nextKey))
	return r
}

func (c *wbClient) call(t *testing.T, method, path string, fields map[string]any, out any) {
	t.Helper()
	w := httptest.NewRecorder()
	c.api.ServeHTTP(w, c.request(t, method, path, fields))
	if w.Code != http.StatusOK {
		t.Fatalf("%s %s: %d %.200s", method, path, w.Code, w.Body.Bytes())
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(path, err)
		}
	}
}

func (c *wbClient) snapshot(t *testing.T) core.ProjectSnapshot {
	t.Helper()
	var snap core.ProjectSnapshot
	c.call(t, "GET", "/api/projects", nil, &snap)
	if snap.Workspaces != nil {
		c.scope = map[string]any{"projectId": snap.Environment.ProjectID, "environmentRevision": snap.Environment.Revision, "workspaceId": snap.Workspaces.Selected, "workspaceRevision": snap.Workspaces.Revision}
	}
	return snap
}

func (c *wbClient) detail(t *testing.T, id string) core.FocusDetail {
	t.Helper()
	var d core.FocusDetail
	c.call(t, "POST", wbFocus+"detail", map[string]any{"focusId": id}, &d)
	return d
}

func wbElement(t *testing.T, d core.FocusDetail, id string) core.Element {
	t.Helper()
	for _, e := range d.Elements {
		if e.ID == id {
			return e
		}
	}
	t.Fatalf("element %s missing in Focus %s", id, d.Focus.ID)
	return core.Element{}
}

func (c *wbClient) cursor(t *testing.T) uint64 {
	t.Helper()
	var result primary.Changes
	c.call(t, "GET", "/api/changes", nil, &result)
	return result.Cursor
}

type wbPair [2]*wbClient

// Build both independent requests before releasing either handler. Determine the
// winner from HTTP responses so the assertions work with either lock order.
func (pair wbPair) race(t *testing.T, method, path string, commands [2]map[string]any) int {
	t.Helper()
	before := [2]uint64{pair[0].cursor(t), pair[1].cursor(t)}
	start := make(chan struct{})
	type response struct {
		index int
		reply *httptest.ResponseRecorder
	}
	done := make(chan response, 2)
	for i, c := range pair {
		r := c.request(t, method, path, commands[i])
		go func() {
			<-start
			w := httptest.NewRecorder()
			c.api.ServeHTTP(w, r)
			done <- response{i, w}
		}()
	}
	close(start)
	replies := [2]*httptest.ResponseRecorder{}
	for range pair {
		result := <-done
		replies[result.index] = result.reply
	}
	winner := -1
	for i, w := range replies {
		switch w.Code {
		case 200:
			if winner >= 0 {
				t.Fatal(path, "both commands committed")
			}
			winner = i
		case 409:
			var failure struct{ Error string }
			if json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Error != "stale_revision" {
				t.Fatalf("%s: unexpected conflict: %.200s", path, w.Body.Bytes())
			}
		default:
			t.Fatalf("%s: %d %.200s", path, w.Code, w.Body.Bytes())
		}
	}
	if winner < 0 {
		t.Fatal(path, "neither command committed")
	}
	for i, c := range pair {
		if got := c.cursor(t); got != before[i]+1 {
			t.Fatalf("%s client %d cursor %d -> %d", path, i, before[i], got)
		}
	}
	return winner
}

func newWBPair(t *testing.T) (wbPair, core.FocusReceipt) {
	t.Helper()
	ctx := t.Context()
	store, id, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	const password = "disposable workbench qualification password"
	if err := store.SetOwnerPassword(ctx, password, false); err != nil {
		t.Fatal(err)
	}
	h := primary.New(store)
	api, err := NewPrimaryAPI(h, wbOrigin)
	if err != nil {
		t.Fatal(err)
	}
	var pair wbPair
	for i := range pair {
		login, err := h.Login(ctx, password)
		if err != nil {
			t.Fatal(err)
		}
		scope, err := h.OpenContext(ctx, login.Token, login.CSRF, id)
		if err != nil {
			t.Fatal(err)
		}
		pair[i] = &wbClient{api: api, login: login, context: scope}
	}
	a, b := pair[0], pair[1]
	if a.context.ContextID == b.context.ContextID || a.login.Token == b.login.Token || a.context.ProfileID != b.context.ProfileID || a.context.Generation != b.context.Generation {
		t.Fatal("expected two independent contexts on one profile generation")
	}
	a.call(t, "POST", "/api/projects", map[string]any{"name": "Concurrent native editing"}, nil)
	snap := a.snapshot(t)
	if snap.Workspaces == nil {
		t.Fatal("missing initiation workspace")
	}
	if private := b.snapshot(t); len(private.Projects) != 0 || private.Environment.ProjectID != "" {
		t.Fatal("unfinished Project was visible to the peer")
	}
	var receipt core.FocusReceipt
	a.call(t, "POST", wbFocus+"create", map[string]any{"initialType": core.SheetType, "rowCount": 1, "columnCount": 1, "compositionRevision": 1, "requestId": "62ddae8f-42a8-4c4e-a4cf-a58e6d861370", "body": "", "x": 0, "y": 0}, &receipt)
	published := b.snapshot(t)
	if len(published.Projects) != 1 || published.Projects[0].ID != snap.Environment.ProjectID {
		t.Fatal("peer cannot see published Project")
	}
	project := published.Projects[0]
	b.call(t, "POST", "/api/projects/launch", map[string]any{"id": project.ID, "revision": project.Revision, "environmentRevision": published.Environment.Revision}, nil)
	a.snapshot(t)
	b.snapshot(t)
	if a.scope["workspaceId"] != b.scope["workspaceId"] || b.scope["projectId"] != project.ID {
		t.Fatal("clients opened different workspaces")
	}
	return pair, receipt
}

func (c *wbClient) addElement(t *testing.T, focusID, kind string) string {
	t.Helper()
	before := c.detail(t, focusID)
	fields := map[string]any{"action": "create", "type": kind, "focusId": focusID, "revision": before.Focus.Revision, "x": 0, "y": 0}
	if kind == core.TableType {
		fields["rowCount"] = 1
		fields["columnCount"] = 1
	}
	var after core.FocusDetail
	c.call(t, "POST", wbFocus+"elements", fields, &after)
	known := map[string]bool{}
	for _, e := range before.Elements {
		known[e.ID] = true
	}
	for _, e := range after.Elements {
		if !known[e.ID] && e.Type == kind {
			return e.ID
		}
	}
	t.Fatalf("no new %s", kind)
	return ""
}

func wbStructured(focusID string, e core.Element) map[string]any {
	return map[string]any{"focusId": focusID, "elementId": e.ID, "contentRevision": e.ContentRevision, "structured": e.Structured, "convertedColumns": []string{}}
}

func TestPrimaryWorkbenchConcurrentEdits(t *testing.T) {
	pair, receipt := newWBPair(t)
	focus, sheet := receipt.FocusID, receipt.ElementID
	table := pair[0].addElement(t, focus, core.TableType)
	chart := pair[0].addElement(t, focus, core.ChartType)

	t.Run("table", func(t *testing.T) {
		var commands [2]map[string]any
		values := [2]string{"first literal", "second literal"}
		for i, c := range pair {
			e := wbElement(t, c.detail(t, focus), table)
			col := e.Structured.Columns[0].ID
			e.Structured.Rows[0].Cells[col] = values[i]
			commands[i] = wbStructured(focus, e)
		}
		winner := pair.race(t, "POST", wbFocus+"structured", commands)
		for _, c := range pair {
			e := wbElement(t, c.detail(t, focus), table)
			original := commands[winner]["structured"].(*core.StructuredContent)
			if !reflect.DeepEqual(original, e.Structured) || e.ContentRevision != commands[winner]["contentRevision"].(int64)+1 {
				t.Fatal("Table row, column, literal or revision diverged", e)
			}
		}
	})
	t.Run("sheet and bound chart", func(t *testing.T) {
		var commands [2]map[string]any
		inputs := [2]string{"=1+2", "=2+2"}
		var cell core.Binding
		for i, c := range pair {
			e := wbElement(t, c.detail(t, focus), sheet)
			cell = core.Binding{Kind: "sheet", ElementID: sheet, RowID: e.Sheet.Rows[0].ID, ColumnID: e.Sheet.Columns[0].ID}
			patch := core.SheetPatch{Cells: []core.CellInput{{RowID: cell.RowID, ColumnID: cell.ColumnID, Input: inputs[i]}}}
			commands[i] = map[string]any{"focusId": focus, "elementId": sheet, "contentRevision": e.ContentRevision, "patch": patch}
		}
		winner := pair.race(t, "POST", wbFocus+"sheet", commands)
		value := float64(3 + winner)
		for _, c := range pair {
			var page core.Page
			c.call(t, "POST", wbFocus+"sheet-page", map[string]any{"focusId": focus, "elementId": sheet, "row": 0, "column": 0, "rows": 1, "columns": 1}, &page)
			if len(page.Cells) != 1 || page.Cells[0].OriginalInput != inputs[winner] || page.Cells[0].Input != inputs[winner] || page.Cells[0].Value != calc.Number(value) || page.Revision != commands[winner]["contentRevision"].(int64)+1 {
				t.Fatal(page)
			}
		}
		titles := [2]string{"First chart", "Second chart"}
		for i, c := range pair {
			e := wbElement(t, c.detail(t, focus), chart)
			spec := core.Chart{Type: "line", Title: titles[i], Series: []core.ChartSeries{{Label: "Cell", Source: &cell}}}
			commands[i] = map[string]any{"focusId": focus, "elementId": chart, "contentRevision": e.ContentRevision, "chart": spec}
		}
		winner = pair.race(t, "POST", wbFocus+"chart", commands)
		for _, c := range pair {
			e := wbElement(t, c.detail(t, focus), chart)
			if e.ContentRevision != commands[winner]["contentRevision"].(int64)+1 || e.Chart.Title != titles[winner] || len(e.Chart.Series) != 1 || !reflect.DeepEqual(e.Chart.Series[0].Source, &cell) {
				t.Fatal("saved Chart diverged", e)
			}
			var p core.Projection
			c.call(t, "POST", wbFocus+"chart-projection", map[string]any{"focusId": focus, "elementId": chart}, &p)
			if len(p.Series) != 1 || len(p.Series[0].Points) != 1 || p.Series[0].Points[0].Y == nil || *p.Series[0].Points[0].Y != value {
				t.Fatal("wrong authoritative Chart projection", p)
			}
		}
	})
	t.Run("geometry and shared multi-element move", func(t *testing.T) {
		var commands [2]map[string]any
		var rects [2]core.Rect
		for i, c := range pair {
			d := c.detail(t, focus)
			rects[i] = d.Focus.Rect
			rects[i].X += int64(100 + i)
			commands[i] = map[string]any{"focusId": focus, "revision": d.Focus.Revision, "action": "rectangle", "rect": rects[i]}
		}
		winner := pair.race(t, "POST", wbFocus+"change", commands)
		focusRect := rects[winner]
		ids := []string{sheet, chart}
		before := map[string]core.Rect{}
		for i, c := range pair {
			d := c.detail(t, focus)
			if d.Focus.Rect != focusRect {
				t.Fatal("Focus rectangle diverged", d.Focus.Rect)
			}
			for _, id := range ids {
				before[id] = wbElement(t, d, id).Rect
			}
			commands[i] = map[string]any{"focusId": focus, "revision": d.Focus.Revision, "action": "move", "ids": ids, "dx": int64(10 + i), "dy": 0}
		}
		winner = pair.race(t, "POST", wbFocus+"elements", commands)
		for _, c := range pair {
			d := c.detail(t, focus)
			if d.Focus.Rect != focusRect || d.Focus.Revision != commands[winner]["revision"].(int64)+1 {
				t.Fatal("unexpected Focus state", d.Focus)
			}
			for _, id := range ids {
				want := before[id]
				want.X += int64(10 + winner)
				if got := wbElement(t, d, id).Rect; got != want {
					t.Fatal(id, "multi-element move diverged", got, want)
				}
			}
		}
	})
	t.Run("workspace whiteboard", func(t *testing.T) {
		const path = "/api/workspaces/ink"
		var commands [2]map[string]any
		var rects [2]core.Rect
		for i, c := range pair {
			var ink core.WorkspaceInk
			c.call(t, "POST", path, nil, &ink)
			rects[i] = core.Rect{X: int64(1000 + i*100), Y: 120, Width: 100, Height: 66}
			commands[i] = map[string]any{"action": "draw", "rect": rects[i], "revision": ink.Revision, "draw": core.DrawContent{Kind: "rectangle", Stroke: "#778899", Width: 4, Opacity: 1}}
		}
		winner := pair.race(t, "PUT", path, commands)
		var mark string
		for i, c := range pair {
			var ink core.WorkspaceInk
			c.call(t, "POST", path, nil, &ink)
			if len(ink.Entries) != 1 || ink.Entries[0].Rect != rects[winner] || !ink.CanUndo || ink.CanRedo || ink.Revision != commands[winner]["revision"].(int64)+1 {
				t.Fatal(ink)
			}
			if i == 0 {
				mark = ink.Entries[0].ID
			}
			if mark == "" || ink.Entries[0].ID != mark {
				t.Fatal("annotation identity diverged")
			}
		}
	})
	t.Run("kanban transfer", func(t *testing.T) {
		a, b := pair[0], pair[1]
		src := a.addElement(t, focus, core.KanbanType)
		dst := a.addElement(t, focus, core.KanbanType)
		card := core.Card{ID: "01890000-0000-7000-8000-0000000000f1", Title: "Review", Body: "Retain this input", References: []string{}}
		source := wbElement(t, a.detail(t, focus), src)
		source.Structured.Cards = []core.Card{card}
		a.call(t, "POST", wbFocus+"structured", wbStructured(focus, source), nil)
		base := b.detail(t, focus)
		source = wbElement(t, base, src)
		destination := wbElement(t, base, dst)
		intent := map[string]any{"focusId": focus, "sourceId": src, "sourceRevision": source.ContentRevision, "destinationId": dst, "destinationRevision": destination.ContentRevision, "cardId": card.ID, "index": 0}
		target := wbElement(t, a.detail(t, focus), dst)
		target.Structured.Title = "Reviewed destination"
		a.call(t, "POST", wbFocus+"structured", wbStructured(focus, target), nil)
		cursor := b.cursor(t)
		w := httptest.NewRecorder()
		b.api.ServeHTTP(w, b.request(t, "POST", wbFocus+"transfer", intent))
		var failure struct{ Error string }
		if w.Code != 409 || json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Error != "stale_revision" || b.cursor(t) != cursor {
			t.Fatalf("stale destination: %d %.200s", w.Code, w.Body.Bytes())
		}
		for _, c := range pair {
			d := c.detail(t, focus)
			s, target := wbElement(t, d, src), wbElement(t, d, dst)
			if s.ContentRevision != source.ContentRevision || !reflect.DeepEqual(s.Structured.Cards, []core.Card{card}) || len(target.Structured.Cards) != 0 || target.Structured.Title != "Reviewed destination" {
				t.Fatal("rejected transfer changed membership", d)
			}
		}
		// Both clients explicitly review the destination and request the same
		// transfer. Only one may remove and insert the stable card identity.
		var commands [2]map[string]any
		for i, c := range pair {
			d := c.detail(t, focus)
			commands[i] = maps.Clone(intent)
			commands[i]["destinationRevision"] = wbElement(t, d, dst).ContentRevision
		}
		win := pair.race(t, "POST", wbFocus+"transfer", commands)
		for _, c := range pair {
			d := c.detail(t, focus)
			s, target := wbElement(t, d, src), wbElement(t, d, dst)
			if s.ContentRevision != source.ContentRevision+1 || target.ContentRevision != commands[win]["destinationRevision"].(int64)+1 || len(s.Structured.Cards) != 0 || !reflect.DeepEqual(target.Structured.Cards, []core.Card{card}) || target.Structured.Title != "Reviewed destination" {
				t.Fatal("transfer membership, payload or revision diverged", d)
			}
		}
	})
}
