package core

import (
	"context"
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var ErrSourceMissing = errors.New("source unavailable in this profile")
var ErrSourceUsed = errors.New("source in use")
var ErrSourceUnavailable = errors.New("managed bytes unavailable")

type NativeSource struct {
	Key         string   `json:"key,omitempty"`
	QualifiedID string   `json:"qualifiedId,omitempty"`
	Aliases     []string `json:"aliases,omitempty"`
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Revision    int64    `json:"revision"`
	Domain      string   `json:"domain,omitempty"`
	ParentID    string   `json:"parentId,omitempty"`
	Alias       string   `json:"alias,omitempty"`
	ValueType   string   `json:"valueType,omitempty"`
	Value       string   `json:"value,omitempty"`
	SchemaID    string   `json:"schemaId,omitempty"`
	Size        int64    `json:"size,omitempty"`
	Hash        string   `json:"sha256,omitempty"`
}
type ManagedFile struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}
type SourceResolution struct {
	ID     string        `json:"id"`
	Status string        `json:"status"`
	Source *NativeSource `json:"source,omitempty"`
}
type SourceCommand struct {
	Key       *string  `json:"key"`
	Aliases   []string `json:"aliases"`
	Action    string   `json:"action"`
	ID        string   `json:"id"`
	Revision  int64    `json:"revision"`
	Name      string   `json:"name"`
	Domain    string   `json:"domain"`
	ParentID  string   `json:"parentId"`
	SchemaID  string   `json:"schemaId"`
	Alias     *string  `json:"alias"`
	ValueType string   `json:"valueType"`
	Value     *string  `json:"value"`
	Data      []byte   `json:"data"`
	Confirm   bool     `json:"confirm"`
}

func ValidValueType(kind string) bool {
	switch kind {
	case "text", "integer", "decimal", "date", "boolean":
		return true
	}
	return false
}

var decimalLiteral = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?$`)

func ValidSourceValue(kind, value string) bool {
	if !validText(value) {
		return false
	}
	switch kind {
	case "text":
		return true
	case "integer":
		_, err := strconv.ParseInt(value, 10, 64)
		return err == nil
	case "decimal":
		v, err := strconv.ParseFloat(value, 64)
		return err == nil && decimalLiteral.MatchString(value) && !math.IsNaN(v) && !math.IsInf(v, 0)
	case "date":
		_, err := time.Parse("2006-01-02", value)
		return err == nil
	case "boolean":
		return value == "true" || value == "false"
	}
	return false
}
func ValidFileName(s string) bool { return s != "." && s != ".." && !strings.ContainsAny(s, "/\\") }
func (m *Menu) Sources(ctx context.Context) ([]NativeSource, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.Sources(ctx, m.active)
}
func (m *Menu) ChangeSource(ctx context.Context, in SourceCommand) ([]NativeSource, error) {
	var err error
	if in.Action != "delete" && in.Action != "move" {
		in.Name, err = profileName(in.Name)
		if err != nil {
			return nil, err
		}
	}
	if in.Alias != nil && *in.Alias != "" {
		alias, e := profileName(*in.Alias)
		err = e
		in.Alias = &alias
		if err != nil {
			return nil, err
		}
	}
	if in.Key != nil && ((in.Action != "domain" && in.Action != "entity" && in.Action != "update") || !ValidSourceKey(*in.Key)) {
		return nil, ErrInvalid
	}
	if in.Aliases != nil {
		if (in.Action != "entity" && in.Action != "update") || len(in.Aliases) > 32 || in.Alias != nil {
			return nil, ErrInvalid
		}
		for i, a := range in.Aliases {
			v, err := profileName(a)
			if err != nil {
				return nil, err
			}
			in.Aliases[i] = v
		}
	}
	switch in.Action {
	case "domain":
	case "entity":
		if !nativeID.MatchString(in.Domain) {
			return nil, ErrInvalid
		}
	case "schema":
		if !nativeID.MatchString(in.ParentID) || !ValidValueType(in.ValueType) {
			return nil, ErrInvalid
		}
	case "attribute":
		if !nativeID.MatchString(in.ParentID) || in.SchemaID != "" && !nativeID.MatchString(in.SchemaID) {
			return nil, ErrInvalid
		}
	case "folder":
		if !ValidFileName(in.Name) || in.ParentID != "" && !nativeID.MatchString(in.ParentID) {
			return nil, ErrInvalid
		}
	case "move":
		if !nativeID.MatchString(in.ID) || in.Revision < 1 || in.ParentID != "" && !nativeID.MatchString(in.ParentID) {
			return nil, ErrInvalid
		}
	case "import":
		if in.ParentID != "" && !nativeID.MatchString(in.ParentID) || in.Data == nil || len(in.Data) > 1<<20 || !ValidFileName(in.Name) {
			return nil, ErrInvalid
		}
	case "update", "delete":
		if !nativeID.MatchString(in.ID) || in.Revision < 1 || in.Action == "delete" && !in.Confirm {
			return nil, ErrInvalid
		}
	default:
		return nil, ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.ChangeSource(ctx, m.active, in)
}
func (m *Menu) ResolveSources(ctx context.Context, ids []string) ([]SourceResolution, error) {
	if len(ids) > 512 {
		return nil, ErrInvalid
	}
	for _, id := range ids {
		if !nativeID.MatchString(id) {
			return nil, ErrInvalid
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.ResolveSources(ctx, m.active, ids)
}
func (m *Menu) ReadManagedFile(ctx context.Context, id string) (ManagedFile, error) {
	if !nativeID.MatchString(id) {
		return ManagedFile{}, ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.ReadManagedFile(ctx, m.active, id)
}

var registryKey = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

func ValidSourceKey(key string) bool { return registryKey.MatchString(key) }
