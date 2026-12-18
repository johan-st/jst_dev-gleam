// Package api defines the Phos service's NATS messages.
package api

const (
	// StartSubject creates a span and returns a StartResponse.
	StartSubject = "svc.phos.start"
	// EndPrefix routes a span back to the service instance that opened it.
	EndPrefix = "svc.phos.end."
	// SpanPrefix is followed by the trace ID for each completed Phos snapshot.
	SpanPrefix = "phos.spans."
)

// StartRequest opens a root span or continues a W3C trace.
type StartRequest struct {
	Name        string            `json:"name"`
	Traceparent string            `json:"traceparent,omitempty"`
	Attrs       map[string]string `json:"attrs,omitempty"`
}

// StartResponse identifies the span and where to send its EndRequest.
type StartResponse struct {
	Traceparent string `json:"traceparent"`
	EndSubject  string `json:"end_subject"`
}

// EndRequest completes a span and returns the native Phos snapshot as JSON.
// A nonempty Error marks the span failed.
type EndRequest struct {
	Traceparent string `json:"traceparent"`
	Error       string `json:"error,omitempty"`
}
