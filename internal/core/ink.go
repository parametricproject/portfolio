package core

import "context"

type Annotation struct {
	ID   string      `json:"id"`
	Rect Rect        `json:"rect"`
	Draw DrawContent `json:"draw"`
}

type WorkspaceInk struct {
	WorkspaceID string       `json:"workspaceId"`
	Revision    int64        `json:"revision"`
	Entries     []Annotation `json:"entries"`
	CanUndo     bool         `json:"canUndo"`
	CanRedo     bool         `json:"canRedo"`
}

type InkChange struct {
	Revision int64        `json:"revision"`
	Action   string       `json:"action"`
	Rect     *Rect        `json:"rect,omitempty"`
	Draw     *DrawContent `json:"draw,omitempty"`
	IDs      []string     `json:"ids,omitempty"`
}

func ValidAnnotation(r Rect, d *DrawContent) bool {
	if d == nil || d.Start != nil || d.End != nil || !r.withinWorkspace() || !(Visual{Draw: d}).Valid(DrawType) {
		return false
	}
	for _, p := range d.Points {
		if !unitValue(p.X) || !unitValue(p.Y) {
			return false
		}
	}
	return true
}

func (in InkChange) Valid() bool {
	if in.Revision < 1 {
		return false
	}
	switch in.Action {
	case "draw":
		return in.Rect != nil && ValidAnnotation(*in.Rect, in.Draw) && len(in.IDs) == 0
	case "undo", "redo":
		return in.Rect == nil && in.Draw == nil && len(in.IDs) == 0
	case "erase":
		if in.Rect != nil || in.Draw != nil || len(in.IDs) == 0 || len(in.IDs) > 256 {
			return false
		}
		seen := make(map[string]bool, len(in.IDs))
		for _, id := range in.IDs {
			if !nativeID.MatchString(id) || seen[id] {
				return false
			}
			seen[id] = true
		}
		return true
	}
	return false
}

func (m *Menu) WorkspaceInk(ctx context.Context, scope FocusScope) (WorkspaceInk, error) {
	return inWorkspace(m, scope, func(owner string) (WorkspaceInk, error) { return m.profiles.WorkspaceInk(ctx, owner, scope) })
}
func (m *Menu) ChangeWorkspaceInk(ctx context.Context, scope FocusScope, in InkChange) (WorkspaceInk, error) {
	if !in.Valid() {
		return WorkspaceInk{}, ErrFocus
	}
	return inWorkspace(m, scope, func(owner string) (WorkspaceInk, error) { return m.profiles.ChangeWorkspaceInk(ctx, owner, scope, in) })
}
