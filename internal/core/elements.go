package core

import (
	"context"
	"regexp"
	"unicode/utf16"
)

type TextSpan struct {
	Start     int    `json:"start"`
	End       int    `json:"end"`
	Bold      bool   `json:"bold,omitempty"`
	Italic    bool   `json:"italic,omitempty"`
	Underline bool   `json:"underline,omitempty"`
	Heading   int    `json:"heading,omitempty"`
	List      string `json:"list,omitempty"`
	Size      int    `json:"size,omitempty"`
	Color     string `json:"color,omitempty"`
	Align     string `json:"align,omitempty"`
	Reference string `json:"reference,omitempty"`
}
type TextSpans []TextSpan

var textColor = regexp.MustCompile("^#[a-fA-F0-9]{6}$")

func validSpans(body string, spans *TextSpans) bool {
	if spans == nil {
		return true
	}
	units := utf16.Encode([]rune(body))
	previous := 0
	boundary := func(i int) bool { return i == len(units) || units[i] < 0xdc00 || units[i] > 0xdfff }
	for _, s := range *spans {
		if s.Start < previous || s.End <= s.Start || s.End > len(units) || !boundary(s.Start) || !boundary(s.End) {
			return false
		}
		if s.Heading < 0 || s.Heading > 3 || s.Size != 0 && (s.Size < 8 || s.Size > 96) || s.Color != "" && !textColor.MatchString(s.Color) {
			return false
		}
		if s.List != "" && s.List != "number" && s.List != "bullet" || s.Align != "" && s.Align != "left" && s.Align != "center" && s.Align != "right" {
			return false
		}
		if s.Reference != "" && (!nativeID.MatchString(s.Reference) || s.End != s.Start+1 || units[s.Start] != 0xfffc) {
			return false
		}
		previous = s.End
	}
	return true
}

type TableDimensions struct {
	RowCount    int `json:"rowCount,omitempty"`
	ColumnCount int `json:"columnCount,omitempty"`
}

func (d TableDimensions) valid(kind string) bool {
	return d == (TableDimensions{}) || kind == SheetType && d.RowCount >= 1 && d.RowCount <= 4096 && d.ColumnCount >= 1 && d.ColumnCount <= 256 || kind == TableType && d.RowCount >= 1 && d.RowCount <= 32 && d.ColumnCount >= 1 && d.ColumnCount <= 32
}

type ElementChange struct {
	Chart *Chart `json:"chart,omitempty"`
	Visual
	TableDimensions
	FocusID        string   `json:"focusId"`
	Revision       int64    `json:"revision"`
	Action         string   `json:"action"`
	IDs            []string `json:"ids"`
	Type           string   `json:"type"`
	X              int64    `json:"x"`
	Y              int64    `json:"y"`
	DX             int64    `json:"dx"`
	DY             int64    `json:"dy"`
	Rect           Rect     `json:"rect"`
	Degrees        int      `json:"degrees"`
	Step           int      `json:"step"`
	Edge           string   `json:"edge"`
	ConfirmedCount int      `json:"confirmedCount"`
}
type ElementStore interface {
	SourceLinks
	DiscoveryStore
	CalculationStore
	SaveVisual(context.Context, string, FocusScope, VisualChange) (FocusDetail, error)
	MediaStore
	WorkStore
	StructuredStore
	ChangeElements(context.Context, string, FocusScope, ElementChange) (FocusDetail, error)
	Sources(context.Context, string) ([]NativeSource, error)
	ChangeSource(context.Context, string, SourceCommand) ([]NativeSource, error)
	ResolveSources(context.Context, string, []string) ([]SourceResolution, error)
	ReadManagedFile(context.Context, string, string) (ManagedFile, error)
}

// Registered native types have concrete payload storage and an authoring surface.
const TextType = "wb08.text"

var elementDefaults = map[string]Rect{SheetType: {Width: 480, Height: 320}, ChartType: {Width: 400, Height: 300}, DrawType: {Width: 160, Height: 96}, ImageType: {Width: 320, Height: 240}, KanbanType: {Width: 300, Height: 360}, TableType: {Width: 480, Height: 320}, MilestoneType: {Width: 320, Height: 160}, ListType: {Width: 400, Height: 320}, TextType: {Width: 480, Height: 320}}

func InitialElementRect(kind string, x, y int64) (Rect, bool) {
	r, ok := elementDefaults[kind]
	r.X = x
	r.Y = y
	return r, ok && ElementRectValid(r)
}

// CreationRect accepts a consumer-drawn rectangle for Text. Point-based
// creation remains available to existing clients and to the other Workbenches.
func (in ElementChange) CreationRect() (Rect, bool) {
	if in.Rect != (Rect{}) {
		return in.Rect, (in.Type == TextType || in.Type == DrawType || in.Type == ImageType || in.Type == SheetType || in.Type == ChartType) && in.X == 0 && in.Y == 0 && ElementRectValid(in.Rect)
	}
	return InitialElementRect(in.Type, in.X, in.Y)
}

// Keep even the full rotated scroll surface representable in desktop browser layout.
// This bound applies only to internal Focus-local geometry.
const ElementLimit = int64(1 << 20)

func ElementRectValid(r Rect) bool {
	return r.X >= -ElementLimit && r.X <= ElementLimit && r.Y >= -ElementLimit && r.Y <= ElementLimit && r.Width >= 1 && r.Width <= ElementLimit && r.Height >= 1 && r.Height <= ElementLimit
}
func (m *Menu) ChangeElements(ctx context.Context, s FocusScope, in ElementChange) (FocusDetail, error) {
	if !nativeID.MatchString(in.FocusID) || in.Revision < 1 {
		return FocusDetail{}, ErrFocus
	}
	seen := map[string]bool{}
	for _, id := range in.IDs {
		if !nativeID.MatchString(id) || seen[id] {
			return FocusDetail{}, ErrFocus
		}
		seen[id] = true
	}
	if in.Action != "create" && len(seen) == 0 {
		return FocusDetail{}, ErrFocus
	}
	valid := true
	switch in.Action {
	case "create":
		_, valid = in.CreationRect()
		valid = valid && in.Visual.Valid(in.Type) && ((in.Type != DrawType && in.Type != ImageType) || in.Rect != (Rect{})) && len(seen) == 0 && in.TableDimensions.valid(in.Type)
	case "move":
		valid = in.DX >= -2*ElementLimit && in.DX <= 2*ElementLimit && in.DY >= -2*ElementLimit && in.DY <= 2*ElementLimit
	case "resize":
		valid = ElementRectValid(in.Rect)
	case "rotate":
		valid = in.Degrees >= -360 && in.Degrees <= 360
	case "layer":
		valid = in.Step == 1 || in.Step == -1
	case "align":
		valid = in.Edge == "left" || in.Edge == "right" || in.Edge == "center" || in.Edge == "top" || in.Edge == "bottom" || in.Edge == "middle"
	case "delete":
		valid = in.ConfirmedCount > 0
	case "duplicate", "group", "ungroup", "lock", "unlock":
	default:
		valid = false
	}
	if !valid {
		return FocusDetail{}, ErrFocus
	}
	return inWorkspace(m, s, func(owner string) (FocusDetail, error) { return m.profiles.ChangeElements(ctx, owner, s, in) })
}
