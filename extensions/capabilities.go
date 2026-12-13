package extensions

import "context"

// ServerWithShutdown is an optional capability for servers that can drain
// open work before closing. The WebTransport server package composes it into
// its own ServerWithShutdown interface.
type ServerWithShutdown interface {
	// Shutdown gracefully shuts down the server.
	Shutdown(ctx context.Context) error
}
