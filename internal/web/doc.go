// Package web serves the public booking pages: the event list, the slot picker
// in the visitor's time zone, the booking form and the booking link pages.
//
// Rule: pages are server-rendered and work without JavaScript. Handlers hold no
// business rules; they call config, slots and store.
package web
