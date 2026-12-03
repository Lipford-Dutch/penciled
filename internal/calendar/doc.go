// Package calendar reads busy time from ICS feed URLs and reads from and writes
// bookings to Google Calendar.
//
// Rule: it hands busy intervals to the caller in UTC and never decides slots.
// Tests run only against local fakes (httptest), never a real calendar.
package calendar
