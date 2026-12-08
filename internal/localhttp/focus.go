package localhttp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"portfolio/internal/core"
	"strconv"
	"strings"
)

// encoding/json replaces unpaired UTF-16 escape sequences with U+FFFD.
// Reject those before decoding literal consumer text. Input is already valid JSON.
func validEscapes(data []byte) bool {
	for i := 0; i < len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		i++
		if data[i] != 'u' {
			continue
		}
		n, _ := strconv.ParseUint(string(data[i+1:i+5]), 16, 16)
		i += 4
		if n < 0xd800 || n > 0xdfff {
			continue
		}
		if n >= 0xdc00 || i+6 >= len(data) || string(data[i+1:i+3]) != "\\u" {
			return false
		}
		low, err := strconv.ParseUint(string(data[i+3:i+7]), 16, 16)
		if err != nil || low < 0xdc00 || low > 0xdfff {
			return false
		}
		i += 6
	}
	return true
}

func (s *Server) focusRequest(w http.ResponseWriter, r *http.Request) (any, error, bool) {
	if r.Method != "POST" {
		fail(w, 405, "method_denied")
		return nil, nil, false
	}
	var raw json.RawMessage
	op := strings.TrimPrefix(r.URL.Path, "/api/v1/focus/")
	limit := int64(128 << 10)
	if op == "sheet" || op == "chart" || op == "genesis" || op == "create" || op == "elements" {
		limit = 2 << 20
	}
	if !decodeLimited(w, r, &raw, limit) {
		return nil, nil, false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		fail(w, 400, "invalid_json")
		return nil, nil, false
	}
	if len(raw) > 128<<10 && op != "sheet" && op != "chart" && fields["chart"] == nil {
		fail(w, 413, "too_large")
		return nil, nil, false
	}
	extra := ""
	switch op {
	case "sheet":
		extra = "focusId elementId contentRevision patch"
	case "sheet-page":
		extra = "focusId elementId row column rows columns"
	case "chart":
		extra = "focusId elementId contentRevision chart"
	case "chart-projection":
		extra = "focusId elementId"
	case "visual":
		extra = "focusId elementId contentRevision"
	case "composition":
	case "elements":
		var action string
		if json.Unmarshal(fields["action"], &action) != nil {
			return nil, core.ErrFocus, true
		}
		extra = "action focusId revision"
		switch action {
		case "create":
			if _, drawn := fields["rect"]; drawn {
				extra += " type rect"
			} else {
				extra += " type x y"
			}
			if _, sized := fields["rowCount"]; sized {
				extra += " rowCount columnCount"
			}
		case "move":
			extra += " ids dx dy"
		case "resize":
			extra += " ids rect"
		case "rotate":
			extra += " ids degrees"
		case "align":
			extra += " ids edge"
		case "delete":
			extra += " ids confirmedCount"
		case "layer":
			extra += " ids step"
		case "group", "ungroup", "duplicate", "lock", "unlock":
			extra += " ids"
		default:
			return nil, core.ErrFocus, true
		}
	case "structured":
		if !completeStructured(fields["structured"]) {
			return nil, core.ErrFocus, true
		}
		extra = "focusId elementId contentRevision structured convertedColumns"
	case "transfer":
		extra = "focusId sourceId destinationId sourceRevision destinationRevision cardId index"
	case "work":
		if !completeWorkPayload(fields["work"]) {
			return nil, core.ErrFocus, true
		}
		extra = "focusId elementId contentRevision work"
	case "text":
		extra = "focusId elementId contentRevision body"
		if _, ok := fields["spans"]; ok {
			extra += " spans"
		}
	case "detail":
		extra = "focusId"
	case "receipt":
		extra = "requestId"
	case "create", "genesis":
		extra = "body x y compositionRevision requestId"
		if _, typed := fields["initialType"]; typed {
			extra += " initialType"
		}
		if _, sized := fields["rowCount"]; sized {
			extra += " rowCount columnCount"
		}
		if _, exists := fields["name"]; exists {
			extra += " name"
		}
	case "change":
		var action string
		if err := json.Unmarshal(fields["action"], &action); err != nil {
			return nil, core.ErrFocus, true
		}
		switch action {
		case "rename":
			extra = "action focusId revision name"
		case "rectangle":
			extra = "action focusId revision rect"
			var rect map[string]json.RawMessage
			if err := json.Unmarshal(fields["rect"], &rect); err != nil || len(rect) != 4 {
				return nil, core.ErrFocus, true
			}
			for _, k := range []string{"x", "y", "width", "height"} {
				if v, ok := rect[k]; !ok || string(v) == "null" {
					return nil, core.ErrFocus, true
				}
			}
		case "layer":
			extra = "action focusId compositionRevision step"
		case "delete":
			extra = "action focusId revision elementCount confirmation compositionRevision"
		default:
			return nil, core.ErrFocus, true
		}
	default:
		fail(w, 404, "unknown_operation")
		return nil, nil, false
	}
	if op == "visual" || op == "create" || op == "genesis" || op == "elements" && string(fields["action"]) == `"create"` {
		for _, k := range []string{"draw", "image", "chart"} {
			if _, ok := fields[k]; ok {
				extra += " " + k
			}
		}
	}
	if op == "create" || op == "genesis" {
		if _, ok := fields["initialRect"]; ok {
			extra += " initialRect"
		}
	}
	keys := strings.Fields("projectId workspaceId environmentRevision workspaceRevision " + extra)
	for _, key := range keys {
		v, ok := fields[key]
		if !ok || string(v) == "null" {
			return nil, core.ErrFocus, true
		}
	}
	if len(fields) != len(keys) {
		fail(w, 400, "invalid_json")
		return nil, nil, false
	}
	var in struct {
		core.FocusScope
		core.FocusCreation
		FocusID string `json:"focusId"`
	}
	// Decode operation-specific shapes separately: both FocusCreation and a deletion
	// carry a composition revision, but deletion compares a Focus revision too.
	if json.Unmarshal(raw, &in) != nil {
		fail(w, 400, "invalid_json")
		return nil, nil, false
	}
	if _, sized := fields["rowCount"]; sized {
		var nr, nc int
		if json.Unmarshal(fields["rowCount"], &nr) != nil || json.Unmarshal(fields["columnCount"], &nc) != nil || nr < 1 || nc < 1 || nr > 4096 || nc > 256 {
			return nil, core.ErrFocus, true
		}
	}
	ctx := r.Context()
	var result any
	var err error
	switch op {
	case "sheet", "sheet-page", "chart", "chart-projection":
		var wire struct {
			core.FocusScope
			core.CalcRequest
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&wire) != nil || !validCalcPayload(op, fields) {
			return nil, core.ErrFocus, true
		}
		change := wire.CalcRequest
		if change.Chart != nil && change.Chart.Series == nil {
			return nil, core.ErrFocus, true
		}
		result, err = s.menu.Computation(ctx, in.FocusScope, op, change)
	case "visual":
		var change core.VisualChange
		if json.Unmarshal(raw, &change) != nil {
			return nil, core.ErrFocus, true
		}
		result, err = s.menu.SaveVisual(ctx, in.FocusScope, change)
	case "elements":
		var change core.ElementChange
		if json.Unmarshal(raw, &change) != nil {
			return nil, core.ErrFocus, true
		}
		if _, hasRect := fields["rect"]; hasRect {
			var rect map[string]*int64
			if json.Unmarshal(fields["rect"], &rect) != nil || len(rect) != 4 || rect["x"] == nil || rect["y"] == nil || rect["width"] == nil || rect["height"] == nil || !core.ElementRectValid(change.Rect) {
				return nil, core.ErrFocus, true
			}
		}
		result, err = s.menu.ChangeElements(ctx, in.FocusScope, change)
	case "structured":
		var wire struct {
			core.FocusScope
			core.StructuredChange
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&wire) != nil {
			return nil, core.ErrFocus, true
		}
		result, err = s.menu.SaveStructured(ctx, in.FocusScope, wire.StructuredChange)
	case "transfer":
		var wire core.CardTransfer
		if json.Unmarshal(raw, &wire) != nil {
			return nil, core.ErrFocus, true
		}
		result, err = s.menu.TransferCard(ctx, in.FocusScope, wire)
	case "work":
		var wire struct {
			core.FocusScope
			core.WorkChange
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&wire) != nil {
			return nil, core.ErrFocus, true
		}
		result, err = s.menu.SaveWork(ctx, in.FocusScope, wire.WorkChange)
	case "text":
		var wire struct {
			core.FocusScope
			core.TextChange
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&wire) != nil {
			fail(w, 400, "invalid_json")
			return nil, nil, false
		}
		result, err = s.menu.EditText(ctx, in.FocusScope, wire.TextChange)
	case "composition":
		result, err = s.menu.Composition(ctx, in.FocusScope)
	case "detail":
		result, err = s.menu.FocusDetail(ctx, in.FocusScope, in.FocusID)
	case "create", "genesis":
		result, err = s.menu.CreateFocus(ctx, in.FocusScope, in.FocusCreation)
	case "receipt":
		result, err = s.menu.Receipt(ctx, in.FocusScope, in.RequestID)
	case "change":
		var change core.FocusChange
		if json.Unmarshal(raw, &change) != nil {
			fail(w, 400, "invalid_json")
			return nil, nil, false
		}
		result, err = s.menu.ChangeFocus(ctx, in.FocusScope, change)
	}
	return result, err, true
}

// A full replacement must explicitly include both collections. A partial
// client request must never erase items or references by omission.
func completeWorkPayload(raw json.RawMessage) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	present := func(obj map[string]json.RawMessage, keys string) bool {
		for _, key := range strings.Fields(keys) {
			v := obj[key]
			if len(v) == 0 || string(v) == "null" {
				return false
			}
		}
		return true
	}
	if !present(fields, "title completed date notify references items") {
		return false
	}
	var items []map[string]json.RawMessage
	if json.Unmarshal(fields["items"], &items) != nil {
		return false
	}
	for _, item := range items {
		if !present(item, "id title completed date time recurrence references") {
			return false
		}
	}
	return true
}

// Full-replacement drafts must include the owned collections and card body.
// Omitted or null strings in Go would otherwise decode as empty content.
func completeStructured(raw json.RawMessage) bool {
	var v struct {
		Title *string
		Cards *[]struct {
			ID, Title, Body *string
			References      *[]string
		}
		Columns *[]struct{ ID, Name, Type *string }
		Rows    *[]struct {
			ID    *string
			Cells map[string]*string
		}
	}
	if json.Unmarshal(raw, &v) != nil || v.Title == nil {
		return false
	}
	if v.Cards != nil {
		if v.Columns != nil || v.Rows != nil {
			return false
		}
		for _, c := range *v.Cards {
			if c.ID == nil || c.Title == nil || c.Body == nil || c.References == nil {
				return false
			}
		}
		return true
	}
	if v.Columns == nil || v.Rows == nil {
		return false
	}
	for _, c := range *v.Columns {
		if c.ID == nil || c.Name == nil || c.Type == nil {
			return false
		}
	}
	for _, r := range *v.Rows {
		if r.ID == nil || r.Cells == nil {
			return false
		}
		for _, v := range r.Cells {
			if v == nil {
				return false
			}
		}
	}
	return true
}

// A missing input must never clear an existing cell. Empty string is an
// explicit edit. Absent chart series must never erase a prior dataset.
func validCalcPayload(op string, fields map[string]json.RawMessage) bool {
	if op == "sheet" {
		var patch struct {
			Cells []struct{ Input *string }
			Axes  []map[string]json.RawMessage
		}
		if json.Unmarshal(fields["patch"], &patch) != nil {
			return false
		}
		for _, c := range patch.Cells {
			if c.Input == nil {
				return false
			}
		}
		for _, a := range patch.Axes {
			var action string
			if json.Unmarshal(a["action"], &action) != nil {
				return false
			}
			if (action == "insert" || action == "move") && a["index"] == nil || action == "resize" && a["size"] == nil {
				return false
			}
		}
	}
	return true
}
