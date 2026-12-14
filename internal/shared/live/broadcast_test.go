package live

import "testing"

func TestBroadcastKeepsLastChange(t *testing.T) {
	b := NewBroadcast()
	changed, unsubscribe := b.Subscribe()
	b.Notify()
	b.Notify() // must not block on a subscriber that is busy
	select {
	case <-changed:
	default:
		t.Error("subscriber was not notified")
	}
	unsubscribe()
	if len(b.subs) != 0 {
		t.Error("subscriber was not removed")
	}
}
