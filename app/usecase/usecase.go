// Package usecase holds the bot's application layer: what a command or a job
// does, in terms of the domain and of the ports in ports.go. It imports only
// the standard library, the domain and itself, never an adapter: cmd/main.go
// hands it the implementations. usecase_test.go enforces this.
package usecase
