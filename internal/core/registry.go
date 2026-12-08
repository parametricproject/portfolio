package core

import (
	"context"
	"strings"
)

type DiscoveryStore interface {
	SearchSources(context.Context, string, SourceSearch) (SourcePage, error)
	Relationships(context.Context, string, EdgeRequest) (EdgePage, error)
}
type SourceSearch struct {
	Kind          string `json:"kind"`
	Text          string `json:"text"`
	QualifiedID   string `json:"qualifiedId"`
	DomainID      string `json:"domainId"`
	AttributeName string `json:"attributeName"`
	ValueType     string `json:"valueType"`
	Value         string `json:"value"`
	Offset        int    `json:"offset"`
	Limit         int    `json:"limit"`
}
type SourcePage struct {
	Items     []NativeSource `json:"items"`
	More      bool           `json:"more"`
	Ambiguous bool           `json:"ambiguous"`
}

func pageLimit(offset int, limit *int) bool {
	if *limit == 0 {
		*limit = 32
	}
	return offset >= 0 && offset <= 1000000 && *limit > 0 && *limit <= 100
}
func (m *Menu) SearchSources(ctx context.Context, q SourceSearch) (SourcePage, error) {
	if !pageLimit(q.Offset, &q.Limit) || len(q.Text) > 512 || len(q.AttributeName) > 256 || len(q.Value) > 16384 || (q.Kind != "entity" && q.Kind != "managed" && q.Kind != "file" && q.Kind != "folder") {
		return SourcePage{}, ErrInvalid
	}
	if q.QualifiedID != "" {
		d, k, ok := strings.Cut(q.QualifiedID, ".")
		if !ok || !ValidSourceKey(d) || !ValidSourceKey(k) {
			return SourcePage{}, ErrInvalid
		}
	}
	if q.DomainID != "" && !nativeID.MatchString(q.DomainID) {
		return SourcePage{}, ErrInvalid
	}
	if q.AttributeName != "" || q.ValueType != "" || q.Value != "" {
		if q.Kind != "entity" || q.AttributeName == "" || !ValidSourceValue(q.ValueType, q.Value) {
			return SourcePage{}, ErrInvalid
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.SearchSources(ctx, m.active, q)
}

type EdgeRequest struct {
	Action         string `json:"action"`
	ID             string `json:"id"`
	EntityID       string `json:"entityId"`
	SourceID       string `json:"sourceId"`
	TargetID       string `json:"targetId"`
	Name           string `json:"name"`
	Revision       int64  `json:"revision"`
	SourceRevision int64  `json:"sourceRevision"`
	TargetRevision int64  `json:"targetRevision"`
	Offset         int    `json:"offset"`
	Limit          int    `json:"limit"`
}
type Relationship struct {
	ID            string `json:"id"`
	SourceID      string `json:"sourceId"`
	TargetID      string `json:"targetId"`
	Name          string `json:"name"`
	Revision      int64  `json:"revision"`
	SourceMissing bool   `json:"sourceMissing"`
	TargetMissing bool   `json:"targetMissing"`
}
type EdgePage struct {
	Items []Relationship `json:"items"`
	More  bool           `json:"more"`
}

func (m *Menu) Relationships(ctx context.Context, q EdgeRequest) (EdgePage, error) {
	switch q.Action {
	case "list":
		if !nativeID.MatchString(q.EntityID) || !pageLimit(q.Offset, &q.Limit) {
			return EdgePage{}, ErrInvalid
		}
	case "create", "update":
		var err error
		if q.Name, err = profileName(q.Name); err != nil || q.SourceRevision < 1 || q.TargetRevision < 1 {
			return EdgePage{}, ErrInvalid
		}
		if q.Action == "create" && (!nativeID.MatchString(q.SourceID) || !nativeID.MatchString(q.TargetID) || q.SourceID == q.TargetID) {
			return EdgePage{}, ErrInvalid
		}
		if q.Action == "update" && (!nativeID.MatchString(q.ID) || q.Revision < 1) {
			return EdgePage{}, ErrInvalid
		}
	case "delete":
		if !nativeID.MatchString(q.ID) || q.Revision < 1 {
			return EdgePage{}, ErrInvalid
		}
	default:
		return EdgePage{}, ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.Relationships(ctx, m.active, q)
}
