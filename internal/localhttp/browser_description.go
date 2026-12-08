// SPDX-License-Identifier: Apache-2.0
package localhttp

import "strings"

// Browsers commonly disguise their OS. Retain only a coarse display label.
// Neither this value nor an owner-entered label participates in authentication.
func browserDescription(ua string) string {
	osName := "Unknown OS"
	switch {
	case strings.Contains(ua, "iPad"):
		osName = "iPadOS"
	case strings.Contains(ua, "Android"):
		osName = "Android"
	case strings.Contains(ua, "Windows"):
		osName = "Windows"
	case strings.Contains(ua, "Macintosh"):
		osName = "Mac/iPad"
	case strings.Contains(ua, "iPhone"):
		osName = "iOS"
	case strings.Contains(ua, "Fedora"):
		osName = "Fedora Linux"
	case strings.Contains(ua, "Linux"):
		osName = "Linux"
	}
	browser := "Browser"
	switch {
	case strings.Contains(ua, "Edg/"):
		browser = "Edge"
	case strings.Contains(ua, "Firefox/"), strings.Contains(ua, "FxiOS/"):
		browser = "Firefox"
	case strings.Contains(ua, "Chrome/"), strings.Contains(ua, "CriOS/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	}
	return osName + " · " + browser
}
