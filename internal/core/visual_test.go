package core

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"
)

func BenchmarkFreehandAdmission(b *testing.B) {
	for _, n := range []int{480, 2048} {
		d := DrawContent{Kind: "freehand", Stroke: "#102030", Width: 2, Opacity: 1}
		for i := 0; i < n; i++ {
			d.Points = append(d.Points, Point{X: float64(i) / float64(n-1), Y: .5 + .45*math.Sin(float64(i)/20)})
		}
		payload, err := json.Marshal(d)
		if err != nil {
			b.Fatal(err)
		}
		if len(payload) > 120<<10 {
			b.Fatal(len(payload))
		}
		b.Run(fmt.Sprintf("%d-points", n), func(b *testing.B) {

			b.ReportAllocs()
			for b.Loop() {
				var v DrawContent
				if json.Unmarshal(payload, &v) != nil || !(Visual{Draw: &v}).Valid(DrawType) {
					b.Fatal("invalid")
				}
			}
			b.ReportMetric(float64(len(payload)), "JSON-bytes")
		})
	}
}
