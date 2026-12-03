// Package slots is the slot engine: from an event type's rules and a list of
// busy intervals it returns the open exact-time slots or arrival windows.
//
// Rule: no I/O and no clock. It never reads a file, the network, the database
// or time.Now; the caller passes "now" in. All arithmetic is in UTC, with IANA
// zone names used only to place weekly hours on real instants.
package slots
