package loghistory

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

var (
	urls        = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s<>"']+`)
	credentials = regexp.MustCompile(`(?i)\b(?:[\w-]*(?:token|secret|password|passwd|credential|api[-_]?key|authorization|cookie|access[-_]?key|private[-_]?key)|bearer|basic|subscription[-_]?url|auth|signature|session[-_]?id|uuid|key|pwd)\b[\\"']*\s*(?:[:=]|\s)`)
	userinfo    = regexp.MustCompile(`[^\s/@]+:[^\s/@]+@`)
)

func Redact(message string) string {
	line := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, message)
	line = strings.ReplaceAll(line, `\/`, "/")
	if strings.Contains(line, "://") {
		line = urls.ReplaceAllStringFunc(line, func(raw string) string {
			u, err := url.Parse(raw)
			if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
				return "[redacted]"
			}
			return u.Scheme + "://" + u.Host + "/[redacted]"
		})
	}
	if strings.Contains(line, "@") {
		line = userinfo.ReplaceAllString(line, "[redacted]@")
	}
	if i := strings.IndexByte(line, '?'); i >= 0 {
		line = line[:i] + "?[redacted]"
	}
	if m := credentials.FindStringIndex(line); m != nil {
		line = line[:m[0]] + "[redacted]"
	}
	return line
}
