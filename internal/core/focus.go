package core

import (
	"context"
	"errors"
	"regexp"
	"unicode/utf8"
)

var (
	ErrCalculationBudget = errors.New("calculation budget exhausted")
	ErrFocus             = errors.New("invalid focus command")
	ErrFocusMissing      = errors.New("focus record not found")
	ErrRequestID         = errors.New("genesis request ID reused")
	nativeID             = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
	requestID            = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
)

const FocusWidth = 480
const FocusHeight = 320

func focusName(name string) (string, error) {
	if name == "" {
		return "", nil
	}
	return profileName(name)
}

type FocusScope struct {
	ProjectID           string `json:"projectId"`
	WorkspaceID         string `json:"workspaceId"`
	EnvironmentRevision int64  `json:"environmentRevision"`
	WorkspaceRevision   int64  `json:"workspaceRevision"`
}
type Rect struct {
	X      int64 `json:"x"`
	Y      int64 `json:"y"`
	Width  int64 `json:"width"`
	Height int64 `json:"height"`
}

func (r Rect) validPlacement() bool {
	return r.X <= MaxViewportX && r.Width >= 160 && r.Height >= 96 && r.withinWorkspace()
}

func (r Rect) withinWorkspace() bool {
	const maxExactInteger = 1<<53 - 1
	return r.X >= 0 && r.X < maxExactInteger && r.Width >= 1 && r.Width <= maxExactInteger-r.X &&
		r.Y >= 0 && r.Y < WorkspaceHeight && r.Height >= 1 && r.Height <= WorkspaceHeight-r.Y
}

type Focus struct {
	ID           string `json:"id"`
	WorkspaceID  string `json:"workspaceId"`
	Name         string `json:"name"`
	Rect         Rect   `json:"rect"`
	Revision     int64  `json:"revision"`
	ElementCount int64  `json:"elementCount"`
	CreatedAt    string `json:"createdAt"`
	ModifiedAt   string `json:"modifiedAt"`
}
type Element struct {
	Chart *Chart     `json:"chart,omitempty"`
	Sheet *SheetInfo `json:"sheet,omitempty"`
	Visual
	Structured      *StructuredContent `json:"structured,omitempty"`
	Work            *WorkContent       `json:"work,omitempty"`
	Rotation        int                `json:"rotation,omitempty"`
	GroupID         string             `json:"groupId,omitempty"`
	Locked          bool               `json:"locked,omitempty"`
	Spans           *TextSpans         `json:"spans,omitempty"`
	ID              string             `json:"id"`
	FocusID         string             `json:"focusId"`
	Type            string             `json:"type"`
	Rect            Rect               `json:"rect"`
	Order           int64              `json:"order"`
	Body            string             `json:"body"`
	ContentRevision int64              `json:"contentRevision"`
}
type Composition struct {
	WorkspaceID string  `json:"workspaceId"`
	Revision    int64   `json:"compositionRevision"`
	Entries     []Focus `json:"entries"`
}
type FocusDetail struct {
	Revision int64     `json:"compositionRevision"`
	Focus    Focus     `json:"focus"`
	Elements []Element `json:"elements"`
}
type FocusCreation struct {
	Chart *Chart `json:"chart,omitempty"`
	Visual
	InitialRect *Rect  `json:"initialRect,omitempty"`
	InitialType string `json:"initialType,omitempty"`
	TableDimensions
	RequestID string `json:"requestId"`
	Revision  int64  `json:"compositionRevision"`
	Name      string `json:"name"`
	X         int64  `json:"x"`
	Y         int64  `json:"y"`
	Body      string `json:"body"`
}
type FocusReceipt struct {
	FirstInProject bool   `json:"firstInProject"`
	RequestID      string `json:"requestId"`
	FocusID        string `json:"focusId"`
	ElementID      string `json:"elementId"`
}
type FocusChange struct {
	Rect                Rect   `json:"rect"`
	Step                int    `json:"step"`
	Action              string `json:"action"`
	FocusID             string `json:"focusId"`
	Revision            int64  `json:"revision"`
	Name                string `json:"name"`
	Confirmation        string `json:"confirmation"`
	ElementCount        int64  `json:"elementCount"`
	CompositionRevision int64  `json:"compositionRevision"`
}
type TextChange struct {
	Spans           *TextSpans `json:"spans,omitempty"`
	FocusID         string     `json:"focusId"`
	ElementID       string     `json:"elementId"`
	ContentRevision int64      `json:"contentRevision"`
	Body            string     `json:"body"`
}

func validText(body string) bool { return len(body) <= 16384 && utf8.ValidString(body) }
func (m *Menu) EditText(ctx context.Context, s FocusScope, in TextChange) (FocusDetail, error) {
	if !nativeID.MatchString(in.FocusID) || !nativeID.MatchString(in.ElementID) || in.ContentRevision < 1 || !validText(in.Body) || !validSpans(in.Body, in.Spans) {
		return FocusDetail{}, ErrFocus
	}
	return inWorkspace(m, s, func(owner string) (FocusDetail, error) { return m.profiles.EditText(ctx, owner, s, in) })
}

type FocusStore interface {
	WorkspaceInk(context.Context, string, FocusScope) (WorkspaceInk, error)
	ChangeWorkspaceInk(context.Context, string, FocusScope, InkChange) (WorkspaceInk, error)
	ElementStore
	EditText(context.Context, string, FocusScope, TextChange) (FocusDetail, error)
	Composition(context.Context, string, FocusScope) (Composition, error)
	FocusDetail(context.Context, string, FocusScope, string) (FocusDetail, error)
	CreateFocus(context.Context, string, FocusScope, FocusCreation) (FocusReceipt, error)
	Receipt(context.Context, string, FocusScope, string) (FocusReceipt, error)
	ChangeFocus(context.Context, string, FocusScope, FocusChange) (Composition, error)
}

// Hold the same lock as profile switching and Project transitions through the store call.
func inWorkspace[T any](m *Menu, s FocusScope, operation func(string) (T, error)) (T, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var zero T
	if !nativeID.MatchString(s.ProjectID) || !nativeID.MatchString(s.WorkspaceID) || s.WorkspaceRevision < 1 || s.EnvironmentRevision < 1 {
		return zero, ErrFocus
	}
	if m.environment.ProjectID != s.ProjectID || m.environment.Revision != s.EnvironmentRevision {
		return zero, ErrEnvironment
	}
	return operation(m.active)
}
func (m *Menu) Composition(ctx context.Context, s FocusScope) (Composition, error) {
	return inWorkspace(m, s, func(owner string) (Composition, error) { return m.profiles.Composition(ctx, owner, s) })
}
func (m *Menu) FocusDetail(ctx context.Context, s FocusScope, id string) (FocusDetail, error) {
	if !nativeID.MatchString(id) {
		return FocusDetail{}, ErrFocus
	}
	return inWorkspace(m, s, func(owner string) (FocusDetail, error) { return m.profiles.FocusDetail(ctx, owner, s, id) })
}
func (m *Menu) CreateFocus(ctx context.Context, s FocusScope, g FocusCreation) (FocusReceipt, error) {
	name, err := focusName(g.Name)
	if err != nil || !requestID.MatchString(g.RequestID) || g.Revision < 1 || g.X < 0 || g.X > MaxViewportX || g.Y < 0 || g.Y > WorkspaceHeight-FocusHeight || !validText(g.Body) {
		return FocusReceipt{}, ErrFocus
	}
	if g.InitialType != "" && g.InitialType != "empty" {
		if _, ok := elementDefaults[g.InitialType]; !ok {
			return FocusReceipt{}, ErrFocus
		}
	}
	if (g.Chart != nil) != (g.InitialType == ChartType) || !g.TableDimensions.valid(g.InitialType) || g.Body != "" && g.InitialType != "" && g.InitialType != TextType {
		return FocusReceipt{}, ErrFocus
	}
	if !g.Visual.Valid(g.InitialType) || (g.InitialRect != nil) != (g.InitialType == DrawType || g.InitialType == ImageType) || g.InitialRect != nil && !ElementRectValid(*g.InitialRect) {
		return FocusReceipt{}, ErrFocus
	}
	g.Name = name
	return inWorkspace(m, s, func(owner string) (FocusReceipt, error) { return m.profiles.CreateFocus(ctx, owner, s, g) })
}
func (m *Menu) Receipt(ctx context.Context, s FocusScope, id string) (FocusReceipt, error) {
	if !requestID.MatchString(id) {
		return FocusReceipt{}, ErrFocus
	}
	return inWorkspace(m, s, func(owner string) (FocusReceipt, error) { return m.profiles.Receipt(ctx, owner, s, id) })
}
func (m *Menu) ChangeFocus(ctx context.Context, s FocusScope, c FocusChange) (Composition, error) {
	if !nativeID.MatchString(c.FocusID) || (c.Action != "layer" && c.Revision < 1) {
		return Composition{}, ErrFocus
	}
	switch c.Action {
	case "rename":
		name, err := focusName(c.Name)
		if err != nil {
			return Composition{}, ErrFocus
		}
		c.Name = name
	case "rectangle":
		if !c.Rect.validPlacement() {
			return Composition{}, ErrFocus
		}
	case "layer":
		if (c.Step != 1 && c.Step != -1) || c.CompositionRevision < 1 {
			return Composition{}, ErrFocus
		}
	case "delete":
		if c.ElementCount < 0 || c.CompositionRevision < 1 || c.Confirmation == "" {
			return Composition{}, ErrFocus
		}
	default:
		return Composition{}, ErrFocus
	}
	return inWorkspace(m, s, func(owner string) (Composition, error) { return m.profiles.ChangeFocus(ctx, owner, s, c) })
}
