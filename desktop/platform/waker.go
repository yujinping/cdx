package platform

import "sync"

// Waker carries "show the window" from a second launch to the running app.
// The launch handler runs on a goroutine of its own, possibly before the
// window exists, so a request that arrives early is remembered until Bind.
type Waker struct {
	mu      sync.Mutex
	show    func()
	pending bool
}

// Bind registers the function that shows the window. A wake that arrived
// before the window existed runs it at once.
func (w *Waker) Bind(show func()) {
	w.mu.Lock()
	w.show = show
	pending := w.pending
	w.pending = false
	w.mu.Unlock()
	if pending && show != nil {
		show()
	}
}

// Wake asks the running app to show its window.
func (w *Waker) Wake() {
	w.mu.Lock()
	show := w.show
	if show == nil {
		w.pending = true
	}
	w.mu.Unlock()
	if show != nil {
		show()
	}
}
