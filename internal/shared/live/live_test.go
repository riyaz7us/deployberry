package live

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// testSource publishes what it receives, and counts how often it was started and stopped.
type testSource struct {
	values           chan any
	started, stopped atomic.Int32
}

func (s *testSource) open(string) (Source, error) {
	return func(ctx context.Context, publish func(any)) {
		s.started.Add(1)
		defer s.stopped.Add(1)
		for {
			select {
			case <-ctx.Done():
				return
			case v := <-s.values:
				publish(v)
			}
		}
	}, nil
}

func next(t *testing.T, s *Subscription) string {
	t.Helper()
	for {
		select {
		case <-s.Changed():
			if messages := s.Next(); len(messages) == 1 {
				return string(messages[0].Data)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no value")
		}
	}
}

func subscribe(t *testing.T, h *Hub, topics ...string) *Subscription {
	t.Helper()
	s, err := h.Subscribe(topics)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(what)
}

func TestTopicIsSharedAndLingers(t *testing.T) {
	source := &testSource{values: make(chan any)}
	h := NewHub(100 * time.Millisecond)
	h.Register("a", source.open)

	first := subscribe(t, h, "a", "a")
	source.values <- 1
	if got := next(t, first); got != "1" {
		t.Errorf("got %s", got)
	}
	second := subscribe(t, h, "a")
	if got := next(t, second); got != "1" {
		t.Errorf("a new subscriber did not get the last value: %s", got)
	}

	// Moving to another page: the topic is left and watched again at once
	first.Close()
	second.Close()
	third := subscribe(t, h, "a")
	time.Sleep(200 * time.Millisecond)
	if source.started.Load() != 1 || source.stopped.Load() != 0 {
		t.Errorf("started %d times, stopped %d times", source.started.Load(), source.stopped.Load())
	}

	third.Close()
	third.Close() // harmless
	eventually(t, "the source keeps running without subscribers", func() bool { return source.stopped.Load() == 1 })
	if len(h.topics) != 0 {
		t.Error("the topic was not removed")
	}
}

func TestSlowSubscriberGetsLatestValue(t *testing.T) {
	source := &testSource{values: make(chan any)}
	h := NewHub(0)
	h.Register("a", source.open)
	s := subscribe(t, h, "a")
	defer s.Close()
	for i := 1; i <= 3; i++ {
		source.values <- i
	}
	eventually(t, "latest value is missing", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return string(h.topics["a"].data) == "3"
	})
	if got := next(t, s); got != "3" {
		t.Errorf("got %s", got)
	}
	source.values <- 3
	source.values <- 4 // the source is only ready again once the 3 was handled
	if got := next(t, s); got != "4" {
		t.Errorf("an unchanged value was sent: %s", got)
	}
}

func TestSubscribeErrors(t *testing.T) {
	source := &testSource{values: make(chan any)}
	h := NewHub(0)
	h.Register("a", source.open)
	h.Register("bad", func(string) (Source, error) { return nil, errors.New("no") })
	for _, topics := range [][]string{{"a", "missing"}, {"a", "bad:1"}, {""}} {
		if _, err := h.Subscribe(topics); err == nil {
			t.Errorf("%v was accepted", topics)
		}
	}
	eventually(t, "a topic of a refused subscription keeps running", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(h.topics) == 0
	})
}
