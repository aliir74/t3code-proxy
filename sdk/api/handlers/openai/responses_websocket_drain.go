package openai

import (
	"context"
	"sync"

	"github.com/gorilla/websocket"
)

// net/http stops tracking a connection at upgrade. Keep it registered until
// the handler has joined its reader and released the upstream session.
type responsesSockets struct {
	mu       sync.Mutex
	active   map[*websocket.Conn]context.CancelCauseFunc
	draining chan struct{}
	drained  chan struct{}
}

func (s *responsesSockets) register(conn *websocket.Conn, cancel context.CancelCauseFunc) <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drained != nil {
		return nil
	}
	if s.active == nil {
		s.active = make(map[*websocket.Conn]context.CancelCauseFunc)
		s.draining = make(chan struct{})
	}
	s.active[conn] = cancel
	return s.draining
}

func (s *responsesSockets) remove(conn *websocket.Conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.active, conn)
	if s.drained != nil && len(s.active) == 0 {
		close(s.drained)
	}
}

// DrainWebsockets stops admission of new turns and signals when all sessions exit.
func (h *OpenAIResponsesAPIHandler) DrainWebsockets() <-chan struct{} {
	s := &h.sockets
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drained == nil {
		s.drained = make(chan struct{})
		if s.draining != nil {
			close(s.draining)
		}
		if len(s.active) == 0 {
			close(s.drained)
		}
	}
	return s.drained
}

// CloseWebsockets interrupts pending execution and blocked socket I/O when
// the shared shutdown budget expires.
func (h *OpenAIResponsesAPIHandler) CloseWebsockets() {
	h.DrainWebsockets()
	s := &h.sockets
	s.mu.Lock()
	defer s.mu.Unlock()
	for conn, cancel := range s.active {
		cancel(context.Canceled)
		_ = conn.Close()
	}
}
