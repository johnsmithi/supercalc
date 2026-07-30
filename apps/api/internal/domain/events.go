package domain

// Domain event names. A closed set, because the name becomes a metric attribute
// (`event.name`) — a generated or user-derived name would be a cardinality leak.
// Identifiers ride along on the span and the log line instead.
const (
	EventSessionStarted     = "session.started"
	EventCalculationCreated = "calculation.created"
)
