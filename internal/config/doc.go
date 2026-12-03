// Package config reads and writes the config file and the event-type files in
// the data folder.
//
// Rule: these files are the only place settings live. The CLI and the web admin
// both edit settings through this package, so a setup made by hand, in the
// browser or by an agent ends up in the same files.
package config
