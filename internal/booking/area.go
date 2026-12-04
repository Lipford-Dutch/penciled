package booking

import (
	"errors"
	"strings"
	"unicode"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// ErrOutsideArea matches an *OutsideAreaError with errors.Is.
var ErrOutsideArea = errors.New("outside the service area")

// OutsideAreaError means the visitor's postal code is outside the service
// area. It is not a fault: nothing is booked and Message, which the owner
// wrote, is what the visitor should be told.
type OutsideAreaError struct {
	PostalCode string
	Message    string
}

func (e *OutsideAreaError) Error() string { return e.Message }

// Is makes errors.Is(err, ErrOutsideArea) true.
func (e *OutsideAreaError) Is(target error) bool { return target == ErrOutsideArea }

const (
	maxStreet = 200
	maxCity   = 100
	maxPostal = 20
)

// areaZone checks postal against the service area and returns its zone
// ("" when it is in none).
func areaZone(cfg *config.Config, postal string) (string, error) {
	postal = strings.TrimSpace(postal)
	if len(postal) > maxPostal || !config.ValidPostal(config.NormalizePostal(postal)) {
		return "", &ValidationError{Field: "postal_code", Msg: "must be a postal code (letters and digits)"}
	}
	if !cfg.Service.Covers(postal) {
		return "", &OutsideAreaError{PostalCode: postal, Message: cfg.Service.OutsideMessage}
	}
	return cfg.Service.ZoneOf(postal), nil
}

// withAddress fills b's address from req when et is a visit, and checks it
// against the service area. Other types take no address.
func withAddress(b Booking, req Request, cfg *config.Config, et *config.EventType) (Booking, error) {
	if !et.NeedsAddress {
		return b, nil
	}
	b.Street, b.City, b.PostalCode = strings.TrimSpace(req.Street), strings.TrimSpace(req.City), strings.TrimSpace(req.PostalCode)
	for _, f := range []struct {
		field, value string
		max          int
	}{{"street", b.Street, maxStreet}, {"city", b.City, maxCity}, {"postal_code", b.PostalCode, maxPostal}} {
		switch {
		case f.value == "":
			return b, &ValidationError{Field: f.field, Msg: "must not be empty"}
		case len(f.value) > f.max:
			return b, &ValidationError{Field: f.field, Msg: "is too long"}
		case strings.IndexFunc(f.value, unicode.IsControl) >= 0:
			return b, &ValidationError{Field: f.field, Msg: "must be a single line of text"}
		}
	}
	var err error
	b.Zone, err = areaZone(cfg, b.PostalCode)
	return b, err
}
