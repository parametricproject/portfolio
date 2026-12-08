package storage

import (
	"errors"
	"math"
	"portfolio/internal/calc"
	"portfolio/internal/core"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

var chartColor = regexp.MustCompile("^#[0-9a-fA-F]{6}$")

func chartValid(ch *core.Chart) bool {
	if ch == nil || !slices.Contains([]string{"bar", "line", "pie", "scatter"}, ch.Type) || len(ch.Series) > 16 || ch.Type == "pie" && len(ch.Series) > 1 || len(ch.Title) > 320 || len(ch.XLabel) > 320 || len(ch.YLabel) > 320 {
		return false
	}
	count := 0
	for _, s := range ch.Series {
		if len(s.Label) > 320 || s.Color != "" && !chartColor.MatchString(s.Color) || s.Source != nil && (len(s.Points) != 0 || len(s.Entities) != 0) || len(s.Entities) != 0 && len(s.Points) != 0 {
			return false
		}
		if len(s.XEntities) > 0 && (ch.Type != "scatter" || len(s.XEntities) != len(s.Entities)) {
			return false
		}
		for _, b := range s.XEntities {
			if b.Kind != "entity" {
				return false
			}
		}
		count += len(s.Points) + len(s.Entities)
		if count > 4096 {
			return false
		}
		for _, p := range s.Points {
			if len(p.Label) > 320 || !finitePtr(p.X) || !finitePtr(p.Y) {
				return false
			}
		}
		for _, b := range s.Entities {
			if b.Kind != "entity" {
				return false
			}
		}
	}
	return true
}
func finitePtr(p *float64) bool { return p == nil || !math.IsNaN(*p) && !math.IsInf(*p, 0) }
func (x *calculation) checkChart(ch, old *core.Chart) error {
	if !chartValid(ch) {
		return core.ErrFocus
	}
	retained := map[core.Binding]bool{}
	if old != nil {
		for _, s := range old.Series {
			if s.Source != nil {
				retained[*s.Source] = true
			}
			for _, b := range append(slices.Clone(s.Entities), s.XEntities...) {
				retained[b] = true
			}
		}
	}
	for _, s := range ch.Series {
		refs := append(slices.Clone(s.Entities), s.XEntities...)
		if s.Source != nil {
			refs = []core.Binding{*s.Source}
		}
		for _, b := range refs {
			if !retained[b] && (!x.validBinding(b) || !x.numericChartSource(b)) {
				return core.ErrFocus
			}
		}
		if s.Source != nil && s.CategoryColumnID != "" {
			e := x.elements[s.Source.ElementID]
			valid := e.Sheet != nil && axisIndex(e.Sheet.Columns, s.CategoryColumnID) >= 0 || e.Type == core.TableType && slices.ContainsFunc(e.Structured.Columns, func(c core.TableColumn) bool { return c.ID == s.CategoryColumnID })
			if !valid && (old == nil || !slices.ContainsFunc(old.Series, func(o core.ChartSeries) bool {
				return o.Source != nil && *o.Source == *s.Source && o.CategoryColumnID == s.CategoryColumnID
			})) {
				return core.ErrFocus
			}
		}
	}
	return nil
}
func label(v calc.Value) string {
	switch v.Kind {
	case "number":
		return strconv.FormatFloat(v.Number, 'g', -1, 64)
	case "boolean":
		return strconv.FormatBool(v.Boolean)
	default:
		return v.Text
	}
}

type plotInput struct {
	category, value operand
	label           string
}

func fixed(v calc.Value) operand { return operand{literal: v} }
func valOrBlank(n *float64) operand {
	if n == nil {
		return fixed(calc.Blank)
	}
	return fixed(calc.Number(*n))
}
func (x *calculation) seriesInputs(s core.ChartSeries, budget int) ([]plotInput, string) {
	var out []plotInput
	if s.Source == nil {
		if len(s.Entities)+len(s.Points) > budget {
			return nil, "budget"
		}
		for i, b := range s.Entities {
			category := fixed(calc.Blank)
			if len(s.XEntities) > i {
				category = fixed(x.externalValue(s.XEntities[i]))
			}
			var name string
			_ = x.tx.QueryRowContext(x.ctx, "SELECT coalesce(nullif(e.alias,''),e.name)||' · '||a.name FROM native_sources a JOIN native_sources e ON e.id=a.parent_id WHERE a.id=? AND e.id=? AND e.deleted=0 AND a.deleted=0", b.AttributeID, b.EntityID).Scan(&name)
			if name == "" {
				name = strconv.Itoa(i + 1)
			}
			out = append(out, plotInput{category, fixed(x.externalValue(b)), name})
		}
		for _, p := range s.Points {
			out = append(out, plotInput{valOrBlank(p.X), valOrBlank(p.Y), p.Label})
		}
		return out, ""
	}
	b := *s.Source
	e := x.elements[b.ElementID]
	switch b.Kind {
	case "sheet":
		if e.Sheet == nil {
			return nil, "missing"
		}
		sht := e.Sheet
		r1, r2 := axisIndex(sht.Rows, b.RowID), axisIndex(sht.Rows, b.EndRowID)
		if b.EndRowID == "" {
			r2 = r1
		}
		if min(r1, r2) < 0 || axisIndex(sht.Columns, b.ColumnID) < 0 || b.EndColumnID != "" && b.EndColumnID != b.ColumnID || s.CategoryColumnID != "" && axisIndex(sht.Columns, s.CategoryColumnID) < 0 {
			return nil, "missing"
		}
		if max(r1, r2)-min(r1, r2)+1 > budget {
			return nil, "budget"
		}
		for i := min(r1, r2); i <= max(r1, r2); i++ {
			r := sht.Rows[i].ID
			p := plotInput{category: fixed(calc.Blank), value: operand{key: cellKey{e.ID, r, b.ColumnID}}, label: strconv.Itoa(i + 1)}
			if s.CategoryColumnID != "" {
				p.category = operand{key: cellKey{e.ID, r, s.CategoryColumnID}}
			}
			out = append(out, p)
		}
	case "entity":
		if budget < 1 {
			return nil, "budget"
		}
		out = append(out, plotInput{fixed(calc.Blank), fixed(x.externalValue(b)), s.Label})
	case "table":
		if e.Structured == nil || e.Type != core.TableType {
			return nil, "missing"
		}
		w := e.Structured
		cols := map[string]core.TableColumn{}
		for _, col := range w.Columns {
			cols[col.ID] = col
		}
		if cols[b.ColumnID].ID == "" || s.CategoryColumnID != "" && cols[s.CategoryColumnID].ID == "" {
			return nil, "missing"
		}
		type vr struct {
			row   core.TableRow
			v     tableDisplay
			index int
		}
		rows := []vr{}
		for i, row := range w.Rows {
			if b.RowID != "" && b.RowID != row.ID {
				continue
			}
			if w.Filter != nil && w.Filter.Text != "" && !strings.Contains(strings.ToLower(x.tableDisplay(row, cols[w.Filter.ColumnID]).label), strings.ToLower(w.Filter.Text)) {
				continue
			}
			if len(rows) >= budget {
				return nil, "budget"
			}
			p := vr{row: row, index: i}
			if w.Sort != nil {
				p.v = x.tableDisplay(row, cols[w.Sort.ColumnID])
			}
			rows = append(rows, p)
		}
		if w.Sort != nil {
			sort.SliceStable(rows, func(i, j int) bool {
				return compareView(rows[i].v, rows[j].v, w.Sort.Descending) < 0
			})
		}
		for _, r := range rows {
			p := plotInput{category: fixed(calc.Blank), value: fixed(x.tableValue(r.row, cols[b.ColumnID])), label: r.row.Name}
			if p.label == "" {
				p.label = strconv.Itoa(r.index + 1)
			}
			if s.CategoryColumnID != "" {
				p.category = fixed(x.tableCategory(r.row, cols[s.CategoryColumnID]))
			}
			out = append(out, p)
		}
	default:
		return nil, "missing"
	}
	return out, ""
}
func (x *calculation) project(ch *core.Chart, revision int64) (core.Projection, error) {
	out := core.Projection{Revision: revision, Series: []core.ProjectedSeries{}}
	inputs := make([][]plotInput, len(ch.Series))
	remaining := 4096
	var roots []cellKey
	for i, s := range ch.Series {
		a, issue := x.seriesInputs(s, remaining)
		if issue == "budget" {
			out.Error = "budget"
			return out, nil
		}
		if issue != "" {
			a = []plotInput{{label: s.Label, value: fixed(calc.Error(issue)), category: fixed(calc.Blank)}}
		}
		if len(a) > remaining {
			out.Error = "budget"
			return out, nil
		}
		inputs[i] = a
		remaining -= len(a)
		for _, p := range a {
			for _, v := range []operand{p.category, p.value} {
				if v.key.sheet != "" {
					roots = append(roots, v.key)
				}
			}
		}
	}
	if err := x.evaluate(roots); err != nil {
		if errors.Is(err, errCalcBudget) {
			out.Error = "budget"
			return out, nil
		}
		return out, err
	}
	read := func(o operand) calc.Value {
		if o.key.sheet != "" {
			return x.nodes[o.key].result
		}
		return o.literal
	}
	total := float64(0)
	valid := 0
	for i, items := range inputs {
		series := core.ProjectedSeries{Label: ch.Series[i].Label, Source: ch.Series[i].Source, Points: []core.ProjectedPoint{}}
		if series.Source != nil {
			series.SourceRevision = x.elements[series.Source.ElementID].ContentRevision
		}
		for _, p := range items {
			v, c := read(p.value), read(p.category)
			point := core.ProjectedPoint{ChartPoint: core.ChartPoint{Label: p.label}, Status: "available"}
			if c.Kind != "blank" && (ch.Type != "scatter" || p.label == "") {
				point.Label = label(c)
			}
			if c.Kind == "number" {
				point.X = &c.Number
			}
			if v.Kind == "number" {
				point.Y = &v.Number
			} else {
				point.Status = v.Kind
				if v.Kind == "error" {
					point.Status = v.Text
				}
			}
			if ch.Type == "scatter" && point.X == nil && point.Status == "available" {
				point.Status = "missing_x"
			}
			if ch.Type == "pie" && v.Kind == "number" {
				if v.Number < 0 {
					out.Error = "negative_pie"
				}
				total += v.Number
			}
			if point.Status == "available" {
				valid++
			}
			series.Points = append(series.Points, point)
		}
		out.Series = append(out.Series, series)
	}
	if out.Error == "" && valid == 0 {
		out.Error = "empty"
	}
	if out.Error == "" && ch.Type == "pie" && (total <= 0 || math.IsInf(total, 0)) {
		out.Error = "invalid_pie_total"
	}
	return out, nil
}

// New links must be compatible. Later changes to an existing source are
// represented as point-level errors and never silently replace its identity.
func (x *calculation) numericChartSource(b core.Binding) bool {
	switch b.Kind {
	case "sheet":
		return b.EndColumnID == "" || b.EndColumnID == b.ColumnID
	case "entity":
		var kind string
		return x.tx.QueryRowContext(x.ctx, "SELECT value_type FROM native_sources WHERE id=? AND parent_id=? AND deleted=0", b.AttributeID, b.EntityID).Scan(&kind) == nil && (kind == "integer" || kind == "decimal")
	case "table":
		e := x.elements[b.ElementID]
		for _, col := range e.Structured.Columns {
			if col.ID != b.ColumnID {
				continue
			}
			if col.Type == "integer" || col.Type == "decimal" {
				return true
			}
			if col.Type == "projection" {
				var kind string
				return x.tx.QueryRowContext(x.ctx, "SELECT value_type FROM native_sources WHERE id=? AND kind='schema' AND deleted=0", col.AttributeID).Scan(&kind) == nil && (kind == "integer" || kind == "decimal")
			}
			return false
		}
	}
	return false
}
