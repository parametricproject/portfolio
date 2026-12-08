// SPDX-License-Identifier: Apache-2.0
package localhttp

import "testing"

func TestCoarseBrowserLabels(t *testing.T) {
	cases := map[string]string{
		"Fedora Linux Firefox/161.0":         "Fedora Linux · Firefox",
		"Windows NT Chrome/158.0 Safari/537": "Windows · Chrome",
		"Macintosh Version/18 Safari/605":    "Mac/iPad · Safari",
		"iPad CPU OS 18 Safari/605":          "iPadOS · Safari",
		"private raw agent":                  "Unknown OS · Browser",
	}
	for ua, want := range cases {
		if got := browserDescription(ua); got != want {
			t.Errorf("%q: got %q, want %q", ua, got, want)
		}
	}
}
