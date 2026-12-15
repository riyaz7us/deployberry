// Package live shares changing data, such as statuses and resource usage, with everyone who watches
// it. Data is grouped in topics. A topic is collected once for all its subscribers, and only while
// it has any.
package live

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
)

// linger is how long a topic is still collected after its last subscriber left. Moving between
// pages then neither restarts the collection nor waits for a first value.
const linger = 10 * time.Second

// Source collects a topic and publishes its values until the context ends. Values are sent as JSON;
// one that equals the last is skipped.
type Source func(ctx context.Context, publish func(value any))

// Opener returns the source of a topic. The argument is what follows the colon in topics such as
// "app:12", or "".
type Opener func(arg string) (Source, error)

// Message is the latest value of a topic.
type Message struct {
	Topic string          `json:"topic"`
	Data  json.RawMessage `json:"data"`
}

// Hub connects sources with subscribers.
type Hub struct {
	linger time.Duration

	mu      sync.Mutex
	openers map[string]Opener
	topics  map[string]*topic
}

type topic struct {
	name    string
	data    []byte
	version int // increases with every value
	subs    map[*Subscription]struct{}
	stop    context.CancelFunc
	idle    *time.Timer // set while nobody is subscribed
}

// NewHub returns a hub without topics.
func NewHub(linger time.Duration) *Hub {
	return &Hub{linger: linger, openers: make(map[string]Opener), topics: make(map[string]*topic)}
}

var defaultHub = NewHub(linger)

// Register makes a topic available. Call it at startup.
func Register(name string, open Opener) { defaultHub.Register(name, open) }

// Subscribe starts watching topics.
func Subscribe(names []string) (*Subscription, error) { return defaultHub.Subscribe(names) }

// Register makes a topic available.
func (h *Hub) Register(name string, open Opener) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.openers[name] = open
}

// Subscription receives the values of its topics. It only keeps the latest of each, so a slow
// subscriber skips values but never falls behind.
type Subscription struct {
	hub    *Hub
	wake   chan struct{}
	topics []*topic
	seen   map[*topic]int
}

// Subscribe starts watching topics. The caller closes the subscription.
func (h *Hub) Subscribe(names []string) (*Subscription, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	s := &Subscription{hub: h, wake: make(chan struct{}, 1), seen: make(map[*topic]int)}
	for _, name := range names {
		t, err := h.topic(name)
		if err != nil {
			s.leave()
			return nil, err
		}
		if _, double := t.subs[s]; double {
			continue
		}
		if t.idle != nil {
			t.idle.Stop()
			t.idle = nil
		}
		t.subs[s] = struct{}{}
		s.topics = append(s.topics, t)
	}
	s.signal() // there may be values already
	return s, nil
}

// topic returns the running topic or starts it. The caller holds the lock.
func (h *Hub) topic(name string) (*topic, error) {
	if t, ok := h.topics[name]; ok {
		return t, nil
	}
	kind, arg, _ := strings.Cut(name, ":")
	open, ok := h.openers[kind]
	if !ok {
		return nil, errs.Newf("Unknown topic %q", name)
	}
	source, err := open(arg)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	t := &topic{name: name, subs: make(map[*Subscription]struct{}), stop: cancel}
	h.topics[name] = t
	go func() {
		source(ctx, func(value any) { h.publish(t, value) })
		h.mu.Lock()
		defer h.mu.Unlock()
		h.remove(t) // a source that ended by itself is opened again by the next subscriber
	}()
	return t, nil
}

// remove ends a topic. The caller holds the lock.
func (h *Hub) remove(t *topic) {
	t.stop()
	if h.topics[t.name] == t {
		delete(h.topics, t.name)
	}
}

func (h *Hub) publish(t *topic, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		errs.Log("[live]", errs.Wrapf(err, "Failed to encode the value of topic %s", t.name))
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if bytes.Equal(data, t.data) {
		return
	}
	t.data = data
	t.version++
	for s := range t.subs {
		s.signal()
	}
}

func (s *Subscription) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Changed receives a value when Next has something to return.
func (s *Subscription) Changed() <-chan struct{} { return s.wake }

// Next returns the latest value of every topic that changed since the last call.
func (s *Subscription) Next() []Message {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	var messages []Message
	for _, t := range s.topics {
		if t.version > s.seen[t] {
			s.seen[t] = t.version
			messages = append(messages, Message{Topic: t.name, Data: t.data})
		}
	}
	return messages
}

// Close stops watching.
func (s *Subscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.leave()
}

func (s *Subscription) leave() {
	for _, t := range s.topics {
		if _, subscribed := t.subs[s]; !subscribed {
			continue
		}
		delete(t.subs, s)
		if len(t.subs) > 0 {
			continue
		}
		var idle *time.Timer
		idle = time.AfterFunc(s.hub.linger, func() {
			s.hub.mu.Lock()
			defer s.hub.mu.Unlock()
			if t.idle == idle { // nobody has subscribed in the meantime
				s.hub.remove(t)
			}
		})
		t.idle = idle
	}
	s.topics = nil
}
