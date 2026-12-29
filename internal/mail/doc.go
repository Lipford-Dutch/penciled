// Package mail sends booking updates, reminders and meeting links through
// the owner's SMTP mailbox. It builds calendar invitations and retries queued mail.
//
// Rule: standard library SMTP only and no paid mail service. Tests run against
// a local fake server, never a real mailbox.
package mail
