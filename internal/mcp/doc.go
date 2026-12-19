// Package mcp implements penciled's Model Context Protocol (MCP) server over
// Streamable HTTP (POST /mcp) and local stdio (`penciled mcp`).
//
// Every tool and resource calls internal/ops directly so scopes, validation,
// idempotency, postal/travel checks, booking concurrency and the exclusion of
// visitor cancel/reschedule secrets match /api/v1 exactly.
package mcp
