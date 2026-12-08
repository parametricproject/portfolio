package core

import (
	"context"
	"portfolio/internal/calc"
)

const SheetType = "wb05.spreadsheet"
const ChartType = "wb02.chart"

type Binding struct {
	Kind        string `json:"kind"`
	ElementID   string `json:"elementId,omitempty"`
	RowID       string `json:"rowId,omitempty"`
	ColumnID    string `json:"columnId,omitempty"`
	EndRowID    string `json:"endRowId,omitempty"`
	EndColumnID string `json:"endColumnId,omitempty"`
	EntityID    string `json:"entityId,omitempty"`
	AttributeID string `json:"attributeId,omitempty"`
}
type Axis struct {
	ID   string `json:"id"`
	Size int    `json:"size"`
}
type SheetInfo struct {
	Rows    []Axis `json:"rows"`
	Columns []Axis `json:"columns"`
}
type CellFormat struct {
	Bold   bool   `json:"bold"`
	Italic bool   `json:"italic"`
	Align  string `json:"align"`
	Number string `json:"number"`
}
type CellInput struct {
	RowID    string             `json:"rowId"`
	ColumnID string             `json:"columnId"`
	Input    string             `json:"input"`
	Format   CellFormat         `json:"format"`
	Sources  map[string]Binding `json:"sources"`
}
type ComputedCell struct {
	OriginalInput string `json:"originalInput,omitempty"`
	CellInput
	Value calc.Value `json:"value"`
}
type Page struct {
	ProjectionRevision int64          `json:"projectionRevision"`
	Revision           int64          `json:"revision"`
	Cells              []ComputedCell `json:"cells"`
}
type AxisEdit struct {
	Axis   string `json:"axis"`
	Action string `json:"action"`
	ID     string `json:"id"`
	Index  int    `json:"index"`
	Size   int    `json:"size"`
}
type CellCopy struct {
	SourceElementID string `json:"sourceElementId,omitempty"`
	SourceRevision  int64  `json:"sourceRevision,omitempty"`
	SourceRow       string `json:"sourceRow"`
	SourceColumn    string `json:"sourceColumn"`
	RowID           string `json:"rowId"`
	ColumnID        string `json:"columnId"`
}
type SheetPatch struct {
	Cells  []CellInput `json:"cells"`
	Axes   []AxisEdit  `json:"axes"`
	Copies []CellCopy  `json:"copies"`
}
type ChartPoint struct {
	Label string   `json:"label"`
	X     *float64 `json:"x,omitempty"`
	Y     *float64 `json:"y,omitempty"`
}
type ChartSeries struct {
	XEntities        []Binding    `json:"xEntities,omitempty"`
	Label            string       `json:"label"`
	Color            string       `json:"color"`
	Points           []ChartPoint `json:"points"`
	Source           *Binding     `json:"source,omitempty"`
	CategoryColumnID string       `json:"categoryColumnId,omitempty"`
	Entities         []Binding    `json:"entities,omitempty"`
}
type Chart struct {
	Type   string        `json:"type"`
	Title  string        `json:"title"`
	XLabel string        `json:"xLabel"`
	YLabel string        `json:"yLabel"`
	Legend bool          `json:"legend"`
	Series []ChartSeries `json:"series"`
}
type ProjectedPoint struct {
	ChartPoint
	Status string `json:"status"`
}
type ProjectedSeries struct {
	Source         *Binding         `json:"source,omitempty"`
	SourceRevision int64            `json:"sourceRevision,omitempty"`
	Error          string           `json:"error,omitempty"`
	Label          string           `json:"label"`
	Points         []ProjectedPoint `json:"points"`
}
type Projection struct {
	ProjectionRevision int64             `json:"projectionRevision"`
	Revision           int64             `json:"revision"`
	Series             []ProjectedSeries `json:"series"`
	Error              string            `json:"error,omitempty"`
}
type CalcRequest struct {
	FocusID         string      `json:"focusId"`
	ElementID       string      `json:"elementId"`
	ContentRevision int64       `json:"contentRevision"`
	Row             int         `json:"row"`
	Column          int         `json:"column"`
	Rows            int         `json:"rows"`
	Columns         int         `json:"columns"`
	Patch           *SheetPatch `json:"patch"`
	Chart           *Chart      `json:"chart"`
}

type CalculationStore interface {
	Computation(context.Context, string, FocusScope, string, CalcRequest) (any, error)
}

func (m *Menu) Computation(ctx context.Context, s FocusScope, op string, in CalcRequest) (any, error) {
	if !nativeID.MatchString(in.FocusID) || !nativeID.MatchString(in.ElementID) {
		return nil, ErrFocus
	}
	return inWorkspace(m, s, func(owner string) (any, error) { return m.profiles.Computation(ctx, owner, s, op, in) })
}
