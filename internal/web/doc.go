// Package web serves the public booking pages: the event list, the slot picker
// in the visitor's time zone, the booking form, the booking link pages and
// /healthz.
//
// Pages are server-rendered HTML and work without JavaScript. All booking
// logic goes through booking.Service.
package web
