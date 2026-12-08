package core

import "testing"

func TestWorkspaceAnnotationBounds(t *testing.T) {
	mark := &DrawContent{Kind: "line", Width: 1, Opacity: 1, Stroke: "#000000", Points: []Point{{}, {X: 1, Y: 1}}}
	// At the furthest camera origin, marks across the visible area are still legal.
	rect := Rect{X: MaxViewportX + 50, Y: 1079, Width: 120, Height: 1}
	if !ValidAnnotation(rect, mark) {
		t.Fatal("rejected legal edge")
	}
	for _, bad := range []Rect{{X: -1, Width: 1, Height: 1}, {X: 1<<53 - 2, Width: 2, Height: 1}, {Width: 1, Y: 1079, Height: 2}, {Width: 0, Height: 1}} {
		if ValidAnnotation(bad, mark) {
			t.Fatal("accepted invalid geometry", bad)
		}
	}
	mark.Start = &DrawAnchor{TargetID: "target"}
	if ValidAnnotation(rect, mark) {
		t.Fatal("accepted annotation anchor")
	}
	mark.Start = nil
	mark.Points[0].X = -.01
	if ValidAnnotation(rect, mark) {
		t.Fatal("accepted point outside annotation")
	}
}
