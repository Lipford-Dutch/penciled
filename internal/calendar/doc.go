// Package calendar reads busy time from ICS feeds, Google Calendar and CalDAV.
// It writes confirmed appointments back to Google Calendar and CalDAV.
//
// Rule: it hands busy intervals to the caller in UTC and never decides slots.
// Tests run only against local fakes (httptest), never a real calendar.
package calendar
