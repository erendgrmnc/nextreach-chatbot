package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// sseStream writes Server-Sent Events per the plan §3 contract. Clients read
// it via fetch + ReadableStream (a POST body rules out EventSource).
type sseStream struct {
	writer  http.ResponseWriter
	flusher http.Flusher
}

func newSSEStream(w http.ResponseWriter) (*sseStream, error) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, fmt.Errorf("response writer does not support flushing")
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	return &sseStream{writer: w, flusher: flusher}, nil
}

func (stream *sseStream) emit(event string, payload any) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return
	}
	fmt.Fprintf(stream.writer, "event: %s\ndata: %s\n\n", event, encoded)
	stream.flusher.Flush()
}
