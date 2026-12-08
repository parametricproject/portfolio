// SPDX-License-Identifier: Apache-2.0

// Package primary dispatches single-owner requests to profile-scoped Core
// operations. Transport construction is separate from listener startup.
package primary

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"sync"
	"time"

	"portfolio/internal/core"
)

type Storage interface {
	OwnerInitialized(context.Context) (bool, error)
	ClaimOwner(context.Context, string, string) error
	SetOwnerPassword(context.Context, string, bool) error
	SessionPolicy(context.Context) (core.SessionPolicy, error)
	SaveSessionPolicy(context.Context, core.SessionPolicy) error
	Identity(context.Context) (string, string, error)
	RegistryReady(context.Context) error
	SaveWorkLocation(context.Context, core.ClientContext, core.DeviceInfo, string, *core.WorkLocation) error
	LabelWork(context.Context, []string, string) error
	SavedWork(context.Context) ([]core.SavedWork, error)
	ContextBindings(context.Context) ([]core.ContextBinding, error)
	DeleteScopedProfile(context.Context, string, string, string, int64) error
	PrepareArchive(context.Context, core.ClientContext, io.Reader, bool) (core.PreparedArchive, error)
	SelectContextProfile(context.Context, string, string, string) error
	ConfirmForContext(context.Context, core.ClientContext, string, string, string, bool) (string, error)
	PruneRecovery(time.Time) error
	ScheduleEligible(context.Context, string, int64, map[string]bool) (string, int64, error)
	List(context.Context) ([]core.Profile, error)
	AvailableProfiles(context.Context, map[string]bool) ([]core.Profile, error)
	RegisterWork(context.Context, core.ClientContext, core.DeviceInfo, string) error
	ContextProfile(context.Context, string) (string, error)
	DiscardContext(context.Context, string) error
	VerifyOwnerPassword(context.Context, string) (int64, error)
	Generation(context.Context, string) (string, error)
	WithProfile(context.Context, *core.ClientNavigation, func(*core.Menu) error) error
}

var (
	ErrLogin       = errors.New("owner authentication required")
	ErrRate        = errors.New("login limit reached")
	ErrCapacity    = errors.New("client capacity reached")
	ErrSession     = errors.New("session unavailable")
	ErrMaintenance = errors.New("profile in maintenance")
	ErrContext     = errors.New("context unavailable")
)

const maxSessions = 32
const maxContexts = 16

type session struct {
	transfers        map[string]transfer
	inspected        map[string]recoveryNotice
	receipts         map[string]receipt
	receiptBytes     int
	id, csrf         string
	device           core.DeviceInfo
	seen             map[string]time.Time
	created, expires time.Time
	contexts         map[string]*core.ClientNavigation
}

type Host struct {
	retainedInspection string
	replacing          string
	activationSession  string
	activationContext  string
	cancelActivation   context.CancelFunc
	inspection         chan struct{}
	frozen             map[string]bool
	failed             bool
	mu                 sync.Mutex
	store              Storage
	now                func() time.Time
	sessions           map[[32]byte]*session
	window             time.Time
	attempts           int
}

type Login struct {
	Token     string
	CSRF      string
	SessionID string
	Expires   time.Time
}

func New(store Storage) *Host {
	return &Host{inspection: make(chan struct{}, 1), frozen: make(map[string]bool), store: store, now: time.Now, sessions: make(map[[32]byte]*session)}
}
func randomID() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func (h *Host) Login(ctx context.Context, password string) (Login, error) {
	return h.LoginTransport(ctx, password, false, false)
}
func (h *Host) LoginTransport(ctx context.Context, password string, protected, remember bool) (Login, error) {
	return h.LoginDevice(ctx, password, protected, remember, core.DeviceInfo{DeviceLabel: "Browser", DeviceDescription: "Browser"})
}
func (h *Host) LoginDevice(ctx context.Context, password string, protected, remember bool, device core.DeviceInfo) (Login, error) {
	if !validDescription(device.DeviceLabel, 80) || !validDescription(device.DeviceDescription, 80) {
		return Login{}, core.ErrInvalid
	}
	if remember && !protected {
		return Login{}, core.ErrInvalid
	}
	// Reserve the attempt before verifying. At most one password derivation
	// runs at once and the fixed window bounds work across all LAN peers.
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.verifyLocked(ctx, password); err != nil {
		return Login{}, err
	}
	now := h.now()
	for key, s := range h.sessions {
		if !now.Before(s.expires) {
			h.dropSession(key)
		}
	}
	if len(h.sessions) >= maxSessions {
		return Login{}, ErrCapacity
	}
	policy, err := h.store.SessionPolicy(ctx)
	if err != nil {
		return Login{}, err
	}
	hours := policy.HTTPHours
	if protected {
		hours = policy.ProtectedHours
	}
	if remember {
		hours = policy.RememberedHours
	}
	token := randomID()
	s := &session{device: device, seen: make(map[string]time.Time), inspected: make(map[string]recoveryNotice), transfers: make(map[string]transfer), receipts: make(map[string]receipt), id: randomID(), csrf: randomID(), created: now, expires: now.Add(time.Duration(hours) * time.Hour), contexts: make(map[string]*core.ClientNavigation)}
	h.sessions[sha256.Sum256([]byte(token))] = s
	return Login{token, s.csrf, s.id, s.expires}, nil
}

// sessionLocked also verifies the independent request secret. Callers retain
// the host lock through dispatch so revocation is ordered against commits.
func (h *Host) sessionLocked(token, csrf string) (*session, error) {
	if h.failed {
		return nil, core.ErrRecoveryRestart
	}
	key := sha256.Sum256([]byte(token))
	s := h.sessions[key]
	if s == nil {
		return nil, ErrSession
	}
	if !h.now().Before(s.expires) {
		h.dropSession(key)
		return nil, ErrSession
	}
	if subtle.ConstantTimeCompare([]byte(s.csrf), []byte(csrf)) != 1 {
		return nil, ErrSession
	}
	return s, nil
}

// CheckSession rejects untrusted bodies before decoding. The command checks
// session ownership again while holding the dispatch lock at publication.
func (h *Host) CheckSession(token, csrf string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := h.sessionLocked(token, csrf)
	return err
}

// BrowserSession bootstraps a fresh tab from the host-only cookie after the
// transport enforces the canonical origin and a non-simple request header.
func (h *Host) BrowserSession(token string) (id, csrf string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[sha256.Sum256([]byte(token))]
	if s == nil {
		return "", "", ErrSession
	}
	s, err = h.sessionLocked(token, s.csrf)
	if err != nil {
		return "", "", err
	}
	return s.id, s.csrf, nil
}

func (h *Host) Logout(token, csrf string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := h.sessionLocked(token, csrf); err != nil {
		return err
	}
	h.dropSession(sha256.Sum256([]byte(token)))
	return nil
}
func (h *Host) OpenContext(ctx context.Context, token, csrf, profile string) (core.ClientContext, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, err := h.sessionLocked(token, csrf)
	if err != nil {
		return core.ClientContext{}, err
	}
	if len(s.contexts) >= maxContexts {
		return core.ClientContext{}, ErrCapacity
	}
	if h.frozen[profile] {
		return core.ClientContext{}, ErrMaintenance
	}
	generation, err := h.store.Generation(ctx, profile)
	if err != nil {
		return core.ClientContext{}, err
	}
	scope := core.ClientContext{ContextID: randomID(), ProfileID: profile, Generation: generation}
	if err = h.store.RegisterWork(ctx, scope, s.device, h.activityTime()); err != nil {
		return core.ClientContext{}, err
	}
	s.seen[scope.ContextID] = h.now()
	s.contexts[scope.ContextID] = &core.ClientNavigation{Scope: scope}
	return scope, nil
}

type profileCommand struct {
	rename   bool
	name     string
	revision int64
}

func (h *Host) profile(ctx context.Context, token, csrf string, scope core.ClientContext, cmd profileCommand) (core.Profile, error) {
	var current core.Profile
	var err error
	err = h.WithClient(ctx, token, csrf, scope, func(m *core.Menu) error {
		if cmd.rename {
			current, err = m.Rename(ctx, cmd.name, cmd.revision)
			if err == nil {
				h.publishLocked(scope.ProfileID, scope.Generation)
			}
			if errors.Is(err, core.ErrConflict) {
				current, err = m.Profile(ctx)
				if err == nil {
					return core.ErrConflict
				}
			}
		} else {
			current, err = m.Profile(ctx)
		}
		return err
	})
	return current, err
}

func (h *Host) ReadProfile(ctx context.Context, token, csrf string, scope core.ClientContext) (core.Profile, error) {
	return h.profile(ctx, token, csrf, scope, profileCommand{})
}
func (h *Host) RenameProfile(ctx context.Context, token, csrf string, scope core.ClientContext, name string, revision int64) (core.Profile, error) {
	return h.profile(ctx, token, csrf, scope, profileCommand{rename: true, name: name, revision: revision})
}

func (h *Host) verifyLocked(ctx context.Context, password string) error {
	if err := h.reserveAttempt(); err != nil {
		return err
	}
	if _, err := h.store.VerifyOwnerPassword(ctx, password); err != nil {
		return ErrLogin
	}
	return nil
}

func (h *Host) reserveAttempt() error {
	if h.failed {
		return core.ErrRecoveryRestart
	}
	now := h.now()
	if h.window.IsZero() || !now.Before(h.window.Add(time.Minute)) {
		h.window = now
		h.attempts = 0
	}
	if h.attempts >= 6 {
		return ErrRate
	}
	h.attempts++
	return nil
}
func (h *Host) WithClient(ctx context.Context, token, csrf string, scope core.ClientContext, fn func(*core.Menu) error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, err := h.sessionLocked(token, csrf)
	if err != nil {
		return err
	}
	owned, ok := s.contexts[scope.ContextID]
	if !ok || owned.Scope != scope {
		return ErrContext
	}
	if h.frozen[scope.ProfileID] {
		return ErrMaintenance
	}
	s.seen[scope.ContextID] = h.now()
	return h.store.WithProfile(ctx, owned, fn)
}

func (h *Host) Ready(ctx context.Context) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failed {
		return core.ErrRecoveryRestart
	}
	return h.store.RegistryReady(ctx)
}
