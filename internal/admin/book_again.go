package admin

import "net/url"

// carryField is a customer detail the new appointment form keeps as a
// hidden field while the owner picks a service, date and time.
type carryField struct {
	Name, Value string
}

// carriedNames are the customer details "Book again" fills in.
var carriedNames = []string{"name", "email", "phone", "street", "city", "note"}

// carryFields lists the customer details present in form.
func carryFields(form url.Values) []carryField {
	var out []carryField
	for _, n := range carriedNames {
		if v := form.Get(n); v != "" {
			out = append(out, carryField{Name: n, Value: v})
		}
	}
	return out
}
