package core

import "context"

const KanbanType = "wb01.kanban"
const TableType = "wb03.table"

type Card struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Body       string   `json:"body"`
	References []string `json:"references"`
}
type TableColumn struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	EntityColumnID string `json:"entityColumnId,omitempty"`
	AttributeID    string `json:"attributeId,omitempty"`
}
type TableRow struct {
	Name  string            `json:"name,omitempty"`
	ID    string            `json:"id"`
	Cells map[string]string `json:"cells"`
}
type TableSort struct {
	ColumnID   string `json:"columnId"`
	Descending bool   `json:"descending"`
}
type TableFilter struct {
	ColumnID string `json:"columnId"`
	Text     string `json:"text"`
}
type StructuredContent struct {
	Title   string        `json:"title"`
	Cards   []Card        `json:"cards"`
	Columns []TableColumn `json:"columns"`
	Rows    []TableRow    `json:"rows"`
	Sort    *TableSort    `json:"sort,omitempty"`
	Filter  *TableFilter  `json:"filter,omitempty"`
}
type StructuredChange struct {
	FocusID          string             `json:"focusId"`
	ElementID        string             `json:"elementId"`
	ContentRevision  int64              `json:"contentRevision"`
	Structured       *StructuredContent `json:"structured"`
	ConvertedColumns []string           `json:"convertedColumns"`
}
type CardTransfer struct {
	FocusID             string `json:"focusId"`
	SourceID            string `json:"sourceId"`
	DestinationID       string `json:"destinationId"`
	SourceRevision      int64  `json:"sourceRevision"`
	DestinationRevision int64  `json:"destinationRevision"`
	CardID              string `json:"cardId"`
	Index               int    `json:"index"`
}
type StructuredStore interface {
	SaveStructured(context.Context, string, FocusScope, StructuredChange) (FocusDetail, error)
	TransferCard(context.Context, string, FocusScope, CardTransfer) (FocusDetail, error)
}

func (m *Menu) SaveStructured(ctx context.Context, s FocusScope, in StructuredChange) (FocusDetail, error) {
	return inWorkspace(m, s, func(id string) (FocusDetail, error) { return m.profiles.SaveStructured(ctx, id, s, in) })
}
func (m *Menu) TransferCard(ctx context.Context, s FocusScope, in CardTransfer) (FocusDetail, error) {
	return inWorkspace(m, s, func(id string) (FocusDetail, error) { return m.profiles.TransferCard(ctx, id, s, in) })
}
