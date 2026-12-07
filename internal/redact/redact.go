// Package redact removes secrets and personal data from text before it is logged or shared.
package redact

import (
	"regexp"
	"strings"
)

// secretRe matches token-like key/value pairs: token=..., "token":"...", Authorization: Bearer ...
var secretRe = regexp.MustCompile(`(?i)("?(?:[a-z_]*token|secret|password|passwd|authorization|api[_-]?key)"?\s*[:=]\s*"?)(?:bearer\s+)?[^\s"&,;}]+`)

// Secrets hides the values of token, secret, password and API key fields.
func Secrets(s string) string {
	return secretRe.ReplaceAllString(s, "${1}<redacted>")
}

var (
	ipv4Re = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	// Lovense https hosts carry the IP with dashes: 192-168-1-5.lovense.club
	dashedRe = regexp.MustCompile(`\b(?:\d{1,3}-){3}\d{1,3}\.lovense\.club\b`)
	ipv6Re   = regexp.MustCompile(`(?i)\b(?:[0-9a-f]{1,4}:){2,7}[0-9a-f]{0,4}\b|(?i)\b(?:[0-9a-f]{1,4}:)+:(?:[0-9a-f]{1,4}:?)*\b`)
)

// Options says what else to hide for a shareable report.
type Options struct {
	Nickname string // the in-game name, replaced with <nickname>
	Home     string // the home dir, replaced with ~
}

// Report hides secrets, IP addresses (loopback kept, it says nothing about you),
// the nickname and the home dir.
func Report(s string, o Options) string {
	s = Secrets(s)
	if o.Home != "" && len(o.Home) > 1 {
		s = strings.ReplaceAll(s, o.Home, "~")
	}
	if n := strings.TrimSpace(o.Nickname); n != "" {
		s = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(n)).ReplaceAllString(s, "<nickname>")
	}
	s = dashedRe.ReplaceAllStringFunc(s, func(m string) string {
		if strings.HasPrefix(m, "127-0-0-1.") {
			return m
		}
		return "<ip>.lovense.club"
	})
	s = ipv4Re.ReplaceAllStringFunc(s, func(m string) string {
		if strings.HasPrefix(m, "127.") || m == "0.0.0.0" {
			return m
		}
		return "<ip>"
	})
	s = ipv6Re.ReplaceAllStringFunc(s, func(m string) string {
		if m == "::1" || strings.Count(m, ":") < 2 || isTime(m) {
			return m
		}
		return "<ipv6>"
	})
	return s
}

// isTime keeps clock times like 12:34:56 that look like IPv6 to the regexp.
func isTime(m string) bool {
	for _, p := range strings.Split(m, ":") {
		if len(p) > 2 {
			return false
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				return false
			}
		}
	}
	return true
}
