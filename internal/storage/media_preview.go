package storage

import (
	"context"
	"portfolio/internal/core"
	"portfolio/internal/raster"
)

type previewEntry struct {
	owner, id, hash string
	rev             int64
	p               raster.Preview
}

func (s *Store) previewObject(ctx context.Context, owner string, item core.NativeSource) (raster.Preview, error) {
	dir, err := managedDir(s.root, owner, false)
	if err != nil {
		return raster.Preview{}, core.ErrSourceUnavailable
	}
	defer dir.Close()
	f, err := verifiedObject(dir, item)
	if err != nil {
		return raster.Preview{}, err
	}
	defer f.Close()
	for i, e := range s.previews {
		if e.owner == owner && e.id == item.ID && e.rev == item.Revision && e.hash == item.Hash {
			copy(s.previews[1:i+1], s.previews[:i])
			s.previews[0] = e
			return e.p, nil
		}
	}
	p, err := raster.Decode(ctx, f)
	if err != nil {
		return p, core.ErrInvalid
	}
	if len(s.previews) >= 4 {
		s.previews = s.previews[:3]
	}
	s.previews = append([]previewEntry{{owner, item.ID, item.Hash, item.Revision, p}}, s.previews...)
	return p, nil
}
func (s *Store) MediaPreview(ctx context.Context, owner, id string) (raster.Preview, error) {
	if err := verifyOwner(ctx, s.db, owner); err != nil {
		return raster.Preview{}, err
	}
	item, err := source(ctx, s.db, id)
	if err != nil {
		return raster.Preview{}, err
	}
	if item.Kind != "file" {
		return raster.Preview{}, core.ErrInvalid
	}
	return s.previewObject(ctx, owner, item)
}
