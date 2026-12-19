package admin

import (
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// telLink is the tel: link for a phone number, or "" when it is not one.
// PhoneURI emits only digits, "+" and ";ext=", so the URL is safe as it is.
func telLink(phone string) template.URL { return template.URL(config.PhoneURI(phone)) }

// mapsLink opens address in the maps app of the device that asked. penciled
// looks nothing up: the address goes to a maps app only when the owner taps
// the link. Android hands geo: to whichever app the owner uses; everywhere
// else the Apple Maps address opens the app (iPhone, iPad, Mac) or a page.
func mapsLink(r *http.Request, address string) template.URL {
	if address == "" {
		return ""
	}
	q := url.QueryEscape(address)
	if strings.Contains(r.UserAgent(), "Android") {
		return template.URL("geo:0,0?q=" + q)
	}
	return template.URL("https://maps.apple.com/?q=" + q)
}

var (
	errKeyRe = regexp.MustCompile(`^(?:[\w./<>-]+\.toml: )?([a-z_]+(?:\[\d+\])?(?:\.[a-z_]+(?:\[\d+\])?)*): `)
	rowKeyRe = regexp.MustCompile(`^(windows|zones|travel)\[(\d+)\]\.([a-z_]+)$`)
)

// errorHref links an error that starts with a settings key ("length: ...",
// "config.toml: business.name: ...") to that setting's field, or is "".
func errorHref(msg string) string {
	m := errKeyRe.FindStringSubmatch(msg)
	if m == nil {
		return ""
	}
	key := strings.TrimPrefix(m[1], "service_area.")
	if row := rowKeyRe.FindStringSubmatch(key); row != nil {
		prefix := map[string]string{"windows": "win_", "zones": "zone_", "travel": "travel_"}[row[1]]
		field := strings.TrimPrefix(row[3], "postal_") // a zone's postal_codes field is zone_codes
		return "#" + prefix + field + "_" + row[2]
	}
	table, field, dotted := strings.Cut(key, ".")
	switch {
	case !dotted:
		return "#" + key
	case table == "hours":
		return "#hours_" + field
	case table == "business" && (field == "name" || field == "phone" || field == "email"):
		return "#business_" + field
	case table == "mail" && strings.HasPrefix(field, "password"):
		return "#password"
	case table == "embed":
		return "#allowed_origins"
	}
	return "#" + field
}
