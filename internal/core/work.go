package core

import (
	"context"
	"time"
)

const MilestoneType = "wb07.milestone"
const ListType = "wb09.list"

type ListItem struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Completed  bool     `json:"completed"`
	Date       string   `json:"date"`
	Time       string   `json:"time"`
	Recurrence string   `json:"recurrence"`
	References []string `json:"references"`
}
type WorkContent struct {
	Title      string     `json:"title"`
	Completed  bool       `json:"completed"`
	Date       string     `json:"date"`
	Notify     bool       `json:"notify"`
	References []string   `json:"references"`
	Items      []ListItem `json:"items"`
}
type WorkChange struct {
	FocusID         string       `json:"focusId"`
	ElementID       string       `json:"elementId"`
	ContentRevision int64        `json:"contentRevision"`
	Work            *WorkContent `json:"work"`
}
type WorkTarget struct {
	ProjectID   string `json:"projectId"`
	WorkspaceID string `json:"workspaceId"`
	FocusID     string `json:"focusId"`
	ElementID   string `json:"elementId"`
	ItemID      string `json:"itemId,omitempty"`
}
type Milestone struct {
	WorkTarget
	Title       string `json:"title"`
	ProjectName string `json:"projectName"`
	Completed   bool   `json:"completed"`
	Date        string `json:"date"`
}
type Alert struct {
	Occurrence   string      `json:"occurrence"`
	Acknowledged bool        `json:"acknowledged"`
	ID           string      `json:"id"`
	Source       string      `json:"source"`
	Title        string      `json:"title"`
	ProjectName  string      `json:"projectName,omitempty"`
	Target       *WorkTarget `json:"target,omitempty"`
}
type Policy struct {
	ProjectEnabled bool  `json:"projectEnabled"`
	FocusOverride  *bool `json:"focusOverride"`
	Revision       int64 `json:"revision"`
}
type PolicyRequest struct {
	FocusScope
	FocusID  string `json:"focusId"`
	Revision int64  `json:"revision"`
	Level    string `json:"level"`
	Enabled  *bool  `json:"enabled"`
}
type WorkStore interface {
	AcknowledgeAlert(context.Context, string, string, string) error
	SelectWorkTarget(context.Context, string, WorkNavigation) error
	SaveWork(context.Context, string, FocusScope, WorkChange) (FocusDetail, error)
	Milestones(context.Context, string) ([]Milestone, error)
	Alerts(context.Context, string) ([]Alert, error)
	Policy(context.Context, string, PolicyRequest) (Policy, error)
}

func ClockValid(s string) bool {
	t, e := time.Parse("15:04", s)
	return e == nil && t.Format("15:04") == s
}
func CivilDate(s string) bool { t, e := time.Parse(time.DateOnly, s); return e == nil && t.Year() > 0 }
func (m *Menu) SaveWork(ctx context.Context, s FocusScope, in WorkChange) (FocusDetail, error) {
	if in.Work == nil || in.ContentRevision < 1 || !nativeID.MatchString(in.ElementID) || !nativeID.MatchString(in.FocusID) {
		return FocusDetail{}, ErrFocus
	}
	return inWorkspace(m, s, func(owner string) (FocusDetail, error) { return m.profiles.SaveWork(ctx, owner, s, in) })
}
func (m *Menu) Milestones(ctx context.Context) ([]Milestone, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.Milestones(ctx, m.active)
}
func (m *Menu) AcknowledgeAlert(ctx context.Context, id, occurrence string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == "" || len(id) > 100 || occurrence == "" || len(occurrence) > 160 {
		return ErrInvalid
	}
	return m.profiles.AcknowledgeAlert(ctx, m.active, id, occurrence)
}

func (m *Menu) Alerts(ctx context.Context) ([]Alert, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.Alerts(ctx, m.active)
}
func (m *Menu) Policy(ctx context.Context, in PolicyRequest) (Policy, error) {
	return inWorkspace(m, in.FocusScope, func(owner string) (Policy, error) { return m.profiles.Policy(ctx, owner, in) })
}

// NavigateWork validates the visible origin before switching environments. The
// store selects the destination and handles confirmed discard in one transaction.
type WorkNavigation struct {
	SourceID          string      `json:"sourceId,omitempty"`
	Target            WorkTarget  `json:"target"`
	Origin            Environment `json:"origin"`
	WorkspaceRevision int64       `json:"workspaceRevision"`
	Confirmed         bool        `json:"confirmed"`
	Discard           bool        `json:"discard"`
}

func (m *Menu) NavigateWork(ctx context.Context, in WorkNavigation) (Environment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.recoverInitiation(ctx); err != nil {
		return m.environment, err
	}
	if in.Origin != m.environment {
		return m.environment, ErrConflict
	}
	if in.Origin.ProjectID != "" && !in.Confirmed {
		return m.environment, ErrEnvironment
	}
	if err := m.profiles.SelectWorkTarget(ctx, m.active, in); err != nil {
		return m.environment, err
	}
	m.environment = Environment{ProjectID: in.Target.ProjectID, Revision: m.environment.Revision + 1}
	return m.environment, nil
}
