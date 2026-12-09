// Package domain is the root of the bot's rules. Each area has its own
// subpackage, such as puzzle and solve.
//
// Everything under app/domain imports only the standard library and other
// domain packages, so the rules can be tested without a database, Discord or a
// network. domain_test.go enforces this.
package domain
