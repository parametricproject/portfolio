package core

import (
	"context"
	"errors"
	"regexp"
)

type Preferences struct {
	NotificationTime string            `json:"notificationTime,omitempty"`
	Bindings         map[string]string `json:"bindings"`
	ShowOverlayHints bool              `json:"showOverlayHints"`
	Revision         int64             `json:"revision"`
}

type Settings struct {
	Preferences   Preferences       `json:"preferences"`
	Defaults      map[string]string `json:"defaults"`
	Profiles      []Profile         `json:"profiles"`
	DatabaseBytes int64             `json:"databaseBytes"`
}

type Installation interface {
	Generation(context.Context, string) (string, error)
	RecoveryStore
	List(context.Context) ([]Profile, error)
	Create(context.Context, string) (Profile, error)
	Switch(context.Context, string) (Profile, error)
	Delete(context.Context, string, string, int64) error
	Preferences(context.Context, string) (Preferences, error)
	SavePreferences(context.Context, string, Preferences) (Preferences, error)
	DatabaseBytes(context.Context) (int64, error)
}

var ErrBindings = errors.New("invalid or conflicting key bindings")
var letter = regexp.MustCompile("^[a-z]$")

func Defaults() Preferences {
	keys := map[string]string{}
	for _, k := range []string{"ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Enter", "Escape", "/"} {
		keys[k] = k
	}
	return Preferences{NotificationTime: "09:00", Bindings: keys, ShowOverlayHints: true}
}

// UseAvailableProfiles supplies the registry view for one scoped dispatch while a
// different profile is under maintenance.
func (m *Menu) UseAvailableProfiles(profiles []Profile) { m.availableProfiles = profiles }

func (m *Menu) Settings(ctx context.Context) (Settings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	prefs, err := m.profiles.Preferences(ctx, m.active)
	if err != nil {
		return Settings{}, err
	}
	profiles := m.availableProfiles
	if profiles == nil {
		profiles, err = m.profiles.List(ctx)
	}
	if err != nil {
		return Settings{}, err
	}
	size, err := m.profiles.DatabaseBytes(ctx)
	return Settings{prefs, Defaults().Bindings, profiles, size}, err
}
func (m *Menu) SavePreferences(ctx context.Context, p Preferences) (Preferences, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p.NotificationTime != "" && !ClockValid(p.NotificationTime) {
		return Preferences{}, ErrInvalid
	}
	defaults := Defaults().Bindings
	if len(p.Bindings) != len(defaults) || p.Revision < 0 {
		return Preferences{}, ErrBindings
	}
	used := map[string]bool{}
	for action, original := range defaults {
		key := p.Bindings[action]
		if used[key] || (key != original && !letter.MatchString(key)) {
			return Preferences{}, ErrBindings
		}
		used[key] = true
	}
	return m.profiles.SavePreferences(ctx, m.active, p)
}
func (m *Menu) Create(ctx context.Context, name string) (Profile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	name, err := profileName(name)
	if err != nil {
		return Profile{}, err
	}
	return m.profiles.Create(ctx, name)
}
func (m *Menu) Switch(ctx context.Context, id string) (Profile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.recoverInitiation(ctx); err != nil {
		return Profile{}, err
	}
	if m.environment.ProjectID != "" {
		return Profile{}, ErrEnvironment
	}
	p, err := m.profiles.Switch(ctx, id)
	if err != nil {
		return Profile{}, err
	}
	if p.ID != id {
		return Profile{}, ErrOwnership
	}
	m.environment.Revision++
	m.active = id
	return p, nil
}
func (m *Menu) Delete(ctx context.Context, id, confirmation string, rev int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == m.active || confirmation == "" || rev < 1 {
		return ErrInvalid
	}
	return m.profiles.Delete(ctx, id, confirmation, rev)
}
