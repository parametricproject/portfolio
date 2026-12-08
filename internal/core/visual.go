package core

import (
	"context"
	"math"
)

const DrawType = "wb04.draw"
const ImageType = "wb06.image"

type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}
type DrawAnchor struct {
	TargetID string `json:"targetId"`
	Point
}
type DrawContent struct {
	Kind    string      `json:"kind"`
	Points  []Point     `json:"points"`
	Stroke  string      `json:"stroke"`
	Width   float64     `json:"width"`
	Dashed  bool        `json:"dashed"`
	Fill    string      `json:"fill"`
	Opacity float64     `json:"opacity"`
	Start   *DrawAnchor `json:"start,omitempty"`
	End     *DrawAnchor `json:"end,omitempty"`
}
type Crop struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}
type ImageContent struct {
	SourceID string  `json:"sourceId"`
	Crop     Crop    `json:"crop"`
	Fit      string  `json:"fit"`
	Opacity  float64 `json:"opacity"`
	Aspect   bool    `json:"aspect"`
}
type Visual struct {
	Draw  *DrawContent  `json:"draw,omitempty"`
	Image *ImageContent `json:"image,omitempty"`
}
type VisualChange struct {
	Visual
	FocusID         string `json:"focusId"`
	ElementID       string `json:"elementId"`
	ContentRevision int64  `json:"contentRevision"`
}

func unitValue(v float64) bool { return v >= 0 && v <= 1 }
func (v Visual) Valid(kind string) bool {
	if kind == ImageType {
		im := v.Image
		if im == nil || v.Draw != nil {
			return false
		}
		c := im.Crop
		return nativeID.MatchString(im.SourceID) && unitValue(im.Opacity) && (im.Fit == "contain" || im.Fit == "cover") && unitValue(c.X) && unitValue(c.Y) && c.Width > 0 && c.Height > 0 && c.X+c.Width <= 1.000000000001 && c.Y+c.Height <= 1.000000000001
	}
	if kind != DrawType {
		return v.Draw == nil && v.Image == nil
	}
	d := v.Draw
	if d == nil || v.Image != nil || !textColor.MatchString(d.Stroke) || math.IsNaN(d.Width) || d.Width < 1 || d.Width > 64 || !unitValue(d.Opacity) || d.Fill != "" && !textColor.MatchString(d.Fill) {
		return false
	}
	connector := d.Kind == "line" || d.Kind == "arrow"
	for _, a := range []*DrawAnchor{d.Start, d.End} {
		if a != nil && (!connector || !nativeID.MatchString(a.TargetID) || !unitValue(a.X) || !unitValue(a.Y)) {
			return false
		}
	}
	switch d.Kind {
	case "line", "arrow":
		if len(d.Points) != 2 {
			return false
		}
	case "rectangle", "ellipse":
		if len(d.Points) != 0 {
			return false
		}
	case "freehand":
		if len(d.Points) < 2 || len(d.Points) > 2048 {
			return false
		}
	default:
		return false
	}
	for _, p := range d.Points {
		if math.IsNaN(p.X) || math.IsNaN(p.Y) || !connector && (!unitValue(p.X) || !unitValue(p.Y)) || math.Abs(p.X) > 8*float64(ElementLimit) || math.Abs(p.Y) > 8*float64(ElementLimit) {
			return false
		}
	}
	return true
}
func (m *Menu) SaveVisual(ctx context.Context, scope FocusScope, in VisualChange) (FocusDetail, error) {
	if !nativeID.MatchString(in.FocusID) || !nativeID.MatchString(in.ElementID) || in.ContentRevision < 1 {
		return FocusDetail{}, ErrFocus
	}
	return inWorkspace(m, scope, func(owner string) (FocusDetail, error) { return m.profiles.SaveVisual(ctx, owner, scope, in) })
}
