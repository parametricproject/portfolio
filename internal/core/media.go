package core

import (
	"context"
	"io"
	"os"
	"portfolio/internal/raster"
)

const ManagedLimit int64 = 16 << 20

type MediaStore interface {
	MediaPreview(context.Context, string, string) (raster.Preview, error)
	ImportMedia(context.Context, string, string, string, io.Reader) (NativeSource, error)
	OpenMedia(context.Context, string, string) (*os.File, NativeSource, error)
	MediaCapacity(context.Context, string) (int64, error)
}

func (m *Menu) ImportMedia(ctx context.Context, name, parent string, input io.Reader) (NativeSource, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	name, err := profileName(name)
	if err != nil {
		return NativeSource{}, err
	}
	if !ValidFileName(name) || parent != "" && !nativeID.MatchString(parent) {
		return NativeSource{}, ErrInvalid
	}
	return m.profiles.ImportMedia(ctx, m.active, name, parent, input)
}
func (m *Menu) OpenMedia(ctx context.Context, id string) (*os.File, NativeSource, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !nativeID.MatchString(id) {
		return nil, NativeSource{}, ErrInvalid
	}
	return m.profiles.OpenMedia(ctx, m.active, id)
}
func (m *Menu) MediaCapacity(ctx context.Context) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.MediaCapacity(ctx, m.active)
}

func (m *Menu) MediaPreview(ctx context.Context, id string) (raster.Preview, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !nativeID.MatchString(id) {
		return raster.Preview{}, ErrInvalid
	}
	return m.profiles.MediaPreview(ctx, m.active, id)
}
