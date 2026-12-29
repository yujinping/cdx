package kernel

import (
	"encoding/json"
	"sync"
)

// Hub fan-outs events to every connected SSE client. A client that cannot keep
// up is disconnected instead of growing server memory without bound; the
// browser reconnects and resyncs from /api/pending + thread/read.
type Hub struct {
	mu      sync.Mutex
	clients map[*Client]struct{}
}

// Client is one subscriber of the hub.
type Client struct {
	ch   chan []byte
	done chan struct{}
	once sync.Once
}

// NewHub creates an empty hub.
func NewHub() *Hub {
	return &Hub{clients: make(map[*Client]struct{})}
}

// Add registers a new subscriber.
func (h *Hub) Add() *Client {
	c := &Client{ch: make(chan []byte, 512), done: make(chan struct{})}
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	return c
}

// Events returns the channel of JSON payloads delivered to the client.
func (c *Client) Events() <-chan []byte { return c.ch }

// Done is closed when the client has been removed from the hub.
func (c *Client) Done() <-chan struct{} { return c.done }

// Close signals the subscriber to stop.
func (c *Client) Close() {
	c.once.Do(func() { close(c.done) })
}

// Remove unregisters c and closes it.
func (h *Hub) Remove(c *Client) {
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
