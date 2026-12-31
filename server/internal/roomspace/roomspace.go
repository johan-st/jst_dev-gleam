// Package roomspace keeps experimental room journals and command handlers
// separate when preview and production share a NATS account.
package roomspace

import "os"

// Name scopes a JetStream stream or KV bucket to its deployment.
func Name(base string) string {
	if os.Getenv("ENVIRONMENT") == "preview" {
		return "PREVIEW_" + base
	}
	return base
}

// Subject isolates events, request handlers and ephemeral updates together.
func Subject(base string) string {
	if os.Getenv("ENVIRONMENT") == "preview" {
		return "preview." + base
	}
	return base
}
