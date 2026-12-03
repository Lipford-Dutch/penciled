// Package mail sends confirmation, cancellation and reschedule mail over the
// owner's own SMTP mailbox, with an .ics invite attached.
//
// Rule: standard library SMTP only and no paid mail service. Tests run against
// a local fake server, never a real mailbox.
package mail
