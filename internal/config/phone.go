package config

import "strings"

// maxPhone is the longest phone number accepted, as typed.
const maxPhone = 40

// ValidPhone reports whether s looks like a phone number a person could
// dial: 7 to 20 digits with the usual punctuation, optionally followed by an
// extension ("555 0142", "+1 (386) 555-0142 ext. 12").
func ValidPhone(s string) bool {
	if len(s) > maxPhone {
		return false
	}
	main, ext, hasExt := splitPhone(s)
	if hasExt && (ext == "" || len(ext) > 8 || strings.Trim(ext, "0123456789") != "") {
		return false
	}
	digits := 0
	for i, r := range main {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '+':
			if i != 0 {
				return false
			}
		case !strings.ContainsRune(" -.()/", r):
			return false
		}
	}
	return digits >= 7 && digits <= 20
}

// PhoneURI returns the tel: link that dials s, or "" when s is not a phone
// number. The result holds only digits, "+" and ";ext=", so it is safe in an
// href.
func PhoneURI(s string) string {
	s = strings.TrimSpace(s)
	if !ValidPhone(s) {
		return ""
	}
	main, ext, _ := splitPhone(s)
	var b strings.Builder
	b.WriteString("tel:")
	for _, r := range main {
		if r == '+' || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	if ext != "" {
		b.WriteString(";ext=" + ext)
	}
	return b.String()
}

// splitPhone separates an extension ("ext. 12", "x12", "#12") from s.
func splitPhone(s string) (main, ext string, hasExt bool) {
	low := strings.ToLower(s)
	for _, mark := range []string{"ext", "x", "#"} {
		if i := strings.Index(low, mark); i >= 0 {
			return strings.TrimSpace(low[:i]), strings.TrimLeft(low[i+len(mark):], ". :"), true
		}
	}
	return s, "", false
}
