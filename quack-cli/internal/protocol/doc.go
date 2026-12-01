// Package protocol encodes Quack app requests and decodes app frames into domain
// values. It owns wire validation and framing limits, independent of transport.
// Callers own connections, cancellation of blocking I/O, and execution policy.
package protocol
