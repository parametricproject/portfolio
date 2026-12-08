package core

import "context"

type SourceLinks interface {
	Links(context.Context, string, LinkRequest) (LinkPage, error)
	CopyFile(context.Context, string, CopyRequest) (NativeSource, error)
	Countdown(context.Context, string, TimerRequest) (Timer, error)
}
type LinkRequest struct {
	Action   string `json:"action"`
	ID       string `json:"id"`
	Context  string `json:"context"`
	OwnerID  string `json:"ownerId"`
	TargetID string `json:"targetId"`
	Label    string `json:"label"`
	Revision int64  `json:"revision"`
	Limit    int    `json:"limit"`
	Offset   int    `json:"offset"`
}
type ContextLink struct {
	ID          string `json:"id"`
	Revision    int64  `json:"revision"`
	Context     string `json:"context"`
	OwnerID     string `json:"ownerId"`
	TargetID    string `json:"targetId"`
	Label       string `json:"label"`
	TargetKind  string `json:"targetKind"`
	Missing     bool   `json:"missing"`
	ProjectID   string `json:"projectId,omitempty"`
	WorkspaceID string `json:"workspaceId,omitempty"`
	FocusID     string `json:"focusId,omitempty"`
}
type LinkPage struct {
	Items []ContextLink `json:"items"`
	More  bool          `json:"more"`
}

func (m *Menu) Links(ctx context.Context, q LinkRequest) (LinkPage, error) {
	if q.Label != "" {
		var err error
		q.Label, err = profileName(q.Label)
		if err != nil {
			return LinkPage{}, err
		}
	}
	if !pageLimit(q.Offset, &q.Limit) {
		return LinkPage{}, ErrInvalid
	}
	switch q.Action {
	case "create", "list":
		switch q.Context {
		case "overlay":
			if q.OwnerID != "" {
				return LinkPage{}, ErrInvalid
			}
		case "skills", "interests", "notes", "reminders":
			if !nativeID.MatchString(q.OwnerID) {
				return LinkPage{}, ErrInvalid
			}
		default:
			return LinkPage{}, ErrInvalid
		}
		if q.Action == "create" && !nativeID.MatchString(q.TargetID) {
			return LinkPage{}, ErrInvalid
		}
	case "delete", "update":
		if !nativeID.MatchString(q.ID) || q.Revision < 1 || q.Action == "update" && !nativeID.MatchString(q.TargetID) {
			return LinkPage{}, ErrInvalid
		}
	case "inspect":
		if !nativeID.MatchString(q.TargetID) {
			return LinkPage{}, ErrInvalid
		}
	default:
		return LinkPage{}, ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.Links(ctx, m.active, q)
}

type CopyRequest struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	ParentID string `json:"parentId"`
	Name     string `json:"name"`
}

func (m *Menu) CopyFile(ctx context.Context, q CopyRequest) (NativeSource, error) {
	name, err := profileName(q.Name)
	if err != nil || !ValidFileName(name) || !nativeID.MatchString(q.ID) || q.Revision < 1 || q.ParentID != "" && !nativeID.MatchString(q.ParentID) {
		return NativeSource{}, ErrInvalid
	}
	q.Name = name
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.CopyFile(ctx, m.active, q)
}

type TimerRequest struct {
	Action   string `json:"action"`
	Revision int64  `json:"revision"`
	Seconds  int64  `json:"seconds"`
}
type Timer struct {
	State            string `json:"state"`
	Revision         int64  `json:"revision"`
	RemainingSeconds int64  `json:"remainingSeconds"`
	Deadline         int64  `json:"deadline"`
}

func (m *Menu) Countdown(ctx context.Context, q TimerRequest) (Timer, error) {
	if q.Action != "read" && q.Revision < 1 {
		return Timer{}, ErrInvalid
	}
	switch q.Action {
	case "start":
		if q.Seconds < 1 || q.Seconds > 604800 {
			return Timer{}, ErrInvalid
		}
	case "pause", "resume", "reset", "read":
		if q.Seconds != 0 {
			return Timer{}, ErrInvalid
		}
	default:
		return Timer{}, ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.Countdown(ctx, m.active, q)
}
