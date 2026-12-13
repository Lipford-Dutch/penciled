// Package api serves the owner's versioned REST API at /api/v1 for scripts
// and AI agents. Every request carries a personal or agent token
// ("Authorization: Bearer pen_v1_..."), made with `penciled tokens create`.
// Tokens are scoped (read, book, admin), stored only as SHA-256 hashes, and
// kept apart from the admin's session cookie and the visitors' /b/<token>
// links: this package ignores cookies, and never returns a booking's cancel
// or reschedule token.
//
// Bookings change only through internal/booking, so the API takes the same
// single transaction as the CLI and the pages. Errors are RFC 9457
// application/problem+json with a stable "code" member.
package api
