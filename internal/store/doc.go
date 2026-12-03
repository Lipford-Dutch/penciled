// Package store keeps bookings, their secret tokens and cached busy time in
// SQLite, using the pure-Go modernc.org/sqlite driver.
//
// Rule: this is the only package that imports database/sql. The database is the
// source of truth for bookings; cached busy time is rebuildable. Times are
// stored in UTC.
package store
