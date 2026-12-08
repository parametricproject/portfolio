package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"portfolio/internal/localhttp"
	"testing"

	"portfolio/frontend"
	"portfolio/internal/calc"
	"portfolio/internal/core"

	"portfolio/internal/storage"
)

func TestAuthenticatedCalculationProjectionAndProfileIsolation(t *testing.T) {
	store, owner, err := storage.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	const host = "127.0.0.1:31415"
	server, code := localhttp.New(host, core.NewMenu(owner, store), frontend.Files())
	var token string
	call := func(method, path string, body any, want int, out any) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "http://"+host+path, bytes.NewReader(data))
		req.Header.Set("Origin", "http://"+host)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, w.Code, want, w.Body)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	const sheetPage = "/api/v1/focus/sheet-page"
	const chartProjection = "/api/v1/focus/chart-projection"
	call("POST", sheetPage, nil, 401, nil)
	var session struct{ Token string }
	call("POST", "/api/session", map[string]string{"code": code}, 200, &session)
	token = session.Token
	var other core.Profile
	call("POST", "/api/profiles", map[string]string{"name": "Other profile"}, 200, &other)
	call("POST", "/api/projects", map[string]string{"name": "Calculations"}, 200, nil)
	var snapshot core.ProjectSnapshot
	call("GET", "/api/projects", nil, 200, &snapshot)
	scope := func(fields map[string]any) map[string]any {
		fields["projectId"] = snapshot.Environment.ProjectID
		fields["environmentRevision"] = snapshot.Environment.Revision
		fields["workspaceId"] = snapshot.Workspaces.Selected
		fields["workspaceRevision"] = snapshot.Workspaces.Revision
		return fields
	}
	var receipt core.FocusReceipt
	call("POST", "/api/v1/focus/create", scope(map[string]any{
		"body": "", "x": 0, "y": 0,
		"initialType": core.SheetType, "rowCount": 1, "columnCount": 2, "compositionRevision": 1,
		"requestId": "62ddae8f-42a8-4c4e-a4cf-a58e6d861370",
	}), 200, &receipt)
	var detail core.FocusDetail
	call("POST", "/api/v1/focus/detail", scope(map[string]any{"focusId": receipt.FocusID}), 200, &detail)
	sheet := detail.Elements[0]
	row := sheet.Sheet.Rows[0].ID
	input, result := sheet.Sheet.Columns[0].ID, sheet.Sheet.Columns[1].ID
	writeSheet := func(value string, revision int64, status int, out any) {
		t.Helper()
		patch := core.SheetPatch{Cells: []core.CellInput{{RowID: row, ColumnID: input, Input: value}, {RowID: row, ColumnID: result, Input: "=A1*2"}}}
		call("POST", "/api/v1/focus/sheet", scope(map[string]any{
			"focusId": receipt.FocusID, "elementId": sheet.ID, "contentRevision": revision, "patch": patch,
		}), status, out)
	}
	writeSheet("3", sheet.ContentRevision, 200, &detail)
	call("POST", "/api/v1/focus/elements", scope(map[string]any{
		"action": "create", "type": core.ChartType, "focusId": receipt.FocusID, "revision": detail.Focus.Revision,
		"rect": core.Rect{Width: 240, Height: 160},
	}), 200, &detail)
	chart := detail.Elements[1]
	chartScope := scope(map[string]any{"focusId": receipt.FocusID, "elementId": chart.ID})
	var empty core.Projection
	call("POST", chartProjection, chartScope, 200, &empty)
	if len(empty.Series) != 0 {
		t.Fatal("ordinary Chart must start empty", empty)
	}
	call("POST", "/api/v1/focus/chart", scope(map[string]any{
		"focusId": receipt.FocusID, "elementId": chart.ID, "contentRevision": chart.ContentRevision,
		"chart": core.Chart{Type: "line", Series: []core.ChartSeries{{Label: "Doubled", Source: &core.Binding{
			Kind: "sheet", ElementID: sheet.ID, RowID: row, ColumnID: result,
		}}}},
	}), 200, &detail)
	projected := func(want float64) core.Projection {
		t.Helper()
		var p core.Projection
		call("POST", chartProjection, chartScope, 200, &p)
		if len(p.Series) != 1 || len(p.Series[0].Points) != 1 || p.Series[0].Points[0].Y == nil || *p.Series[0].Points[0].Y != want {
			t.Fatalf("expected chart value %v, got %+v", want, p)
		}
		return p
	}
	before := projected(6)
	writeSheet("5", detail.Elements[0].ContentRevision, 200, &detail)
	writeSheet("999", sheet.ContentRevision, 409, nil)
	after := projected(10)
	if before.Revision != after.Revision || before.ProjectionRevision >= after.ProjectionRevision {
		t.Fatalf("Chart edit and source revisions should advance independently: %+v → %+v", before, after)
	}
	pageScope := scope(map[string]any{"focusId": receipt.FocusID, "elementId": sheet.ID, "row": 0, "column": 1, "rows": 1, "columns": 1})
	var page core.Page
	call("POST", sheetPage, pageScope, 200, &page)
	if len(page.Cells) != 1 || page.Cells[0].Value != calc.Number(10) || page.ProjectionRevision != after.ProjectionRevision {
		t.Fatal(page)
	}
	call("POST", "/api/projects/return", map[string]any{
		"id": snapshot.Environment.ProjectID, "environmentRevision": snapshot.Environment.Revision,
	}, 200, nil)
	call("POST", "/api/profile/switch", map[string]string{"id": other.ID}, 200, &session)
	call("POST", sheetPage, pageScope, 401, nil)
	call("POST", chartProjection, chartScope, 401, nil)
	token = session.Token
	call("POST", sheetPage, pageScope, 409, nil)
	call("POST", chartProjection, chartScope, 409, nil)
	call("POST", "/api/projects", map[string]string{"name": "Unrelated project"}, 200, nil)
	call("GET", "/api/projects", nil, 200, &snapshot)
	call("POST", sheetPage, scope(pageScope), 404, nil)
	call("POST", chartProjection, scope(chartScope), 404, nil)
}
