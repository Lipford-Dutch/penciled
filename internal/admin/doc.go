// Package admin serves the owner's web admin: sign-in, event types, business
// and service-area settings, calendars, mail, bookings and the day sheet.
//
// Rule: every settings edit goes through internal/config to the files; the
// admin keeps no settings of its own anywhere else.
package admin
