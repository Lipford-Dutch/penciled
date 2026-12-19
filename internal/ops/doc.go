// Package ops is the owner's operation contract: the one set of operations
// that the REST API (internal/api), and later MCP and the remote CLI, call
// on behalf of an API token. Each operation names the scope it needs (Op),
// checks it against the Caller, validates its input and calls
// internal/booking, so every transport gets the same rules, errors and
// single booking transaction.
//
// Transports keep their own edges: how a token is carried (only
// "Authorization: Bearer pen_v1_..." for HTTP, never a cookie), status
// codes, headers and wire shapes. What ops returns is already safe to show
// a token holder: a Booking here has no cancel or reschedule token, and
// TokenInfo has no hash.
//
// Errors are those of internal/booking (*booking.ValidationError,
// *booking.OutsideAreaError, booking.ErrSlotTaken, ...), plus
// *NotFoundError (which is booking.ErrNotFound), *ScopeError and
// ErrUnauthorized.
package ops
