package vpnhub

import (
	"net/url"
	"nexus-connect/internal/nexuscrypt"
	"strings"
	"unicode"
)

// NormalizeImport unwraps one subscription deep link. Keep query bytes intact:
// decoding an already plain URL can change a signed token or a literal plus.
func NormalizeImport(input string) (string, error) {
	s := strings.TrimSpace(input)
	if len(s) == 0 || len(s) > 16384 || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", ErrInvalidLink
	}
	if len(s) >= len("happ://add/") && strings.EqualFold(s[:len("happ://add/")], "happ://add/") {
		s = s[len("happ://add/"):]
		if !strings.Contains(s, "://") {
			d, e := url.PathUnescape(s)
			if e != nil {
				return "", ErrInvalidLink
			}
			s = d
		}
		if strings.HasPrefix(strings.ToLower(s), "happ://") {
			return "", ErrInvalidLink
		}
	}
	scheme, path, ok := strings.Cut(s, "://")
	if !ok {
		return "", ErrInvalidLink
	}
	s = strings.ToLower(scheme) + "://" + path
	if base, label, has := strings.Cut(s, "#"); has && !strings.EqualFold(scheme, "https") && !strings.EqualFold(scheme, "happ") {
		s = base + "#" + strings.ReplaceAll(label, " ", "%20")
	}
	if strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r) || strings.ContainsRune("\\\"<>", r)
	}) >= 0 {
		return "", ErrInvalidLink
	}
	if nexuscrypt.IsLink(s) { return s, nil }
	if IsHappEncrypted(s) {
		return s, nil
	}
	_, e := InspectLink(s)
	if e != nil {
		return "", e
	}
	return s, nil
}
func IsHappEncrypted(s string) bool {
	for _, p := range []string{"happ://crypt4/", "happ://crypt5/", "happ://crypt3/", "happ://crypt2/", "happ://crypto/"} {
		if strings.HasPrefix(strings.ToLower(s), p) && len(s) > len(p) {
			return true
		}
	}
	return false
}
