package live

import "sync"

// Broadcast tells subscribers that something has changed. Each wakes at least once after the last
// Notify, however slow it is.
type Broadcast struct {
	mu   sync.Mutex
	subs map[chan struct{}]struct{}
}

// NewBroadcast returns a broadcast without subscribers.
func NewBroadcast() *Broadcast { return &Broadcast{subs: make(map[chan struct{}]struct{})} }

// Subscribe returns a channel that receives a value after changes, and a function to end that.
func (b *Broadcast) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
	}
}

// Notify wakes all subscribers.
func (b *Broadcast) Notify() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
