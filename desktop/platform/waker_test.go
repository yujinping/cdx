package platform

import (
	"sync"
	"testing"
)

func TestWakerRunsOnceBound(t *testing.T) {
	var w Waker
	calls := 0
	w.Bind(func() { calls++ })
	w.Wake()
	w.Wake()
	if calls != 2 {
		t.Fatalf("bound wakes = %d, want 2", calls)
	}
}

func TestWakerRemembersAWakeBeforeTheWindowExists(t *testing.T) {
	var w Waker
	w.Wake()
	w.Wake()
	calls := 0
	w.Bind(func() { calls++ })
	if calls != 1 {
		t.Fatalf("pending wakes = %d, want 1", calls)
	}
	w.Bind(func() { calls++ })
	if calls != 1 {
		t.Fatalf("a bound wake should not replay: %d", calls)
	}
}

func TestWakerIsSafeFromTheLaunchGoroutine(t *testing.T) {
	var w Waker
	var calls int
	var mu sync.Mutex
	w.Bind(func() {
		mu.Lock()
		calls++
		mu.Unlock()
	})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.Wake()
		}()
	}
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if calls != 8 {
		t.Fatalf("concurrent wakes = %d, want 8", calls)
	}
}
