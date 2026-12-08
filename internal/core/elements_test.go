package core

import "testing"

func TestTextSpanBoundariesAndStyles(t *testing.T) {
	const body = "🌱\ufffcab"
	cases := []struct {
		name  string
		spans TextSpans
		valid bool
	}{
		{"literal", nil, true}, {"surrogate pair", TextSpans{{Start: 0, End: 2, Heading: 3, List: "number", Bold: true, Italic: true, Underline: true, Size: 96, Align: "right", Color: "#aa17BF"}}, true},
		{"split surrogate", TextSpans{{Start: 1, End: 2}}, false}, {"overlap", TextSpans{{Start: 0, End: 3}, {Start: 2, End: 3}}, false},
		{"unsupported list", TextSpans{{Start: 2, End: 3, List: "script"}}, false}, {"nonliteral color", TextSpans{{Start: 2, End: 3, Color: "url(example)"}}, false},
		{"invalid size", TextSpans{{Start: 2, End: 3, Size: -1}}, false}, {"reference offset", TextSpans{{Start: 3, End: 4, Reference: "019ace09-80a1-73f2-b1d3-2d002d65cabc"}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if validSpans(body, &c.spans) != c.valid {
				t.Fatal(c)
			}
		})
	}
}
