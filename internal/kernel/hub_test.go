package kernel

import (
	"testing"
	"time"
)

func TestHubBroadcastAndRemove(t *testing.T) {
	k := New(Config{})
	c := k.Hub().Add()
	k.Hub().Broadcast(map[string]any{"type": "hello"})
	select {
	case payload := <-c.Events():
		if string(payload) != `{"type":"hello"}` {
			t.Fatalf("payload = %s", payload)
		}
	case <-time.After(time.Second):
		t.Fatal("no event delivered")
	}
	k.Hub().Remove(c)
	select {
	case <-c.Done():
	case <-time.After(time.Second):
		t.Fatal("client not closed after Remove")
	}
}

func TestHubBroadcastToAllAndCloseAll(t *testing.T) {
	k := New(Config{})
	a, b := k.Hub().Add(), k.Hub().Add()
	k.Hub().Broadcast("ping")
	for i, c := range []*Client{a, b} {
		select {
		case payload := <-c.Events():
			if string(payload) != `"ping"` {
				t.Fatalf("client %d payload = %s", i, payload)
			}
		case <-time.After(time.Second):
			t.Fatalf("client %d got no event", i)
		}
	}
	k.Hub().CloseAll()
	for i, c := range []*Client{a, b} {
		select {
		case <-c.Done():
		case <-time.After(time.Second):
			t.Fatalf("client %d not closed by CloseAll", i)
		}
	}
}
