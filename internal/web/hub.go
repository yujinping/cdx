package web

import (
	"encoding/json"
	"sync"
)

// Hub fan-outs events to every connected SSE client. A client that cannot keep
// up is disconnected instead of growing server memory without bound; the
// browser reconnects and resyncs from /api/pending + thread/read.
type Hub struct {
	mu      sync.Mutex
	clients map[*sseClient]struct{}
}

type sseClient struct {
	ch   chan []byte
	done chan struct{}
	once sync.Once
}

func NewHub() *Hub {
	return &Hub{clients: make(map[*sseClient]struct{})}
}

func (h *Hub) Add() *sseClient {
	c := &sseClient{ch: make(chan []byte, 512), done: make(chan struct{})}
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	return c
}

func (c *sseClient) Close() {
	c.once.Do(func() { close(c.done) })
}

func (h *Hub) Remove(c *sseClient) {
	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		c.Close()
	}
	h.mu.Unlock()
}

// Broadcast sends one JSON event to every client.
func (h *Hub) Broadcast(v any) {
	payload, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c.ch <- payload:
		default:
			delete(h.clients, c)
			c.Close()
		}
	}
}

// CloseAll disconnects every SSE client (used during shutdown).
func (h *Hub) CloseAll() {
	h.mu.Lock()
	for c := range h.clients {
		delete(h.clients, c)
		c.Close()
	}
	h.mu.Unlock()
}
