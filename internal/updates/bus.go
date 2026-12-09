// Package updates carries in-process mailbox-change events from the IDLE
// watcher (internal/imap) to the HTTP layer. It is Squaresphere's update bus: a
// small fan-out with no goroutines of its own, so a subscriber that stops
// reading cannot leak one and a slow consumer cannot stall the IMAP reader.
package updates

import "sync"

// Kind names what changed in a watched mailbox.
type Kind string

const (
	// KindNew reports that the mailbox grew — a new message arrived, the
	// untagged EXISTS response.
	KindNew Kind = "new"
	// KindExpunge reports that a message left the mailbox.
	KindExpunge Kind = "expunge"
	// KindFlags reports that a message's flags changed, e.g. \Seen.
	KindFlags Kind = "flags"
	// KindReset reports that the mailbox's UIDVALIDITY changed on reconnect, so
	// any cache keyed to the old value must be discarded. Everything the
	// consumer holds for the mailbox is stale.
	KindReset Kind = "reset"
)

// Event is one mailbox-change notification.
type Event struct {
	// Mailbox is the mailbox the change happened in.
	Mailbox string
	// Kind is what changed.
	Kind Kind
	// SeqNum is the changed message's sequence number for KindExpunge and
	// KindFlags, and zero otherwise. Sequence numbers are session-scoped
	// (RFC 2683), so a consumer refreshes rather than keys on them.
	SeqNum uint32
	// NumMessages is the mailbox's new message count for KindNew, and zero
	// otherwise.
	NumMessages uint32
}

// DefaultSubscribeBuffer is the per-subscriber queue depth Subscribe uses when
// the caller asks for a non-positive buffer.
const DefaultSubscribeBuffer = 16

// Bus is the update bus: a set of subscribers that Publish fans an Event out
// to. Publish never blocks — an Event is dropped for a subscriber whose buffer
// is full, so a slow HTTP consumer cannot stall the IMAP reader. A Bus starts no
// goroutines, and Unsubscribe or Close removes subscribers and closes their
// channels, so a subscriber never leaks. A Bus is safe for concurrent use.
type Bus struct {
	mu     sync.Mutex
	subs   map[uint64]*Subscription
	nextID uint64
}

// Subscription is one subscriber's view of the bus. Read changes from Events
// and call Unsubscribe when done. A Subscription must be created by Subscribe;
// its zero value is not usable.
type Subscription struct {
	bus *Bus
	id  uint64
	ch  chan Event
}

// NewBus returns an empty Bus.
func NewBus() *Bus {
	return &Bus{subs: make(map[uint64]*Subscription)}
}

// Subscribe registers a subscriber whose Events channel buffers up to buffer
// events; a non-positive buffer selects DefaultSubscribeBuffer. Unsubscribe must
// be called when the subscriber is done, or the subscriber leaks.
func (b *Bus) Subscribe(buffer int) *Subscription {
	if buffer <= 0 {
		buffer = DefaultSubscribeBuffer
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextID++
	s := &Subscription{bus: b, id: b.nextID, ch: make(chan Event, buffer)}
	b.subs[s.id] = s
	return s
}

// Events returns the channel the subscriber reads changes from. It is closed
// when the subscription ends — by Unsubscribe or Bus.Close — so a range over it
// terminates.
func (s *Subscription) Events() <-chan Event { return s.ch }

// Unsubscribe removes the subscription from its bus and closes Events. It is
// idempotent, so a double Unsubscribe cannot close the channel twice.
func (s *Subscription) Unsubscribe() {
	s.bus.mu.Lock()
	defer s.bus.mu.Unlock()
	if _, ok := s.bus.subs[s.id]; !ok {
		return
	}
	delete(s.bus.subs, s.id)
	close(s.ch)
}

// Publish fans e out to every current subscriber without blocking. A subscriber
// whose buffer is full misses the event rather than delaying the publisher; the
// next event will be delivered.
func (b *Bus) Publish(e Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, s := range b.subs {
		select {
		case s.ch <- e:
		default:
		}
	}
}

// Close ends every subscription by closing its Events channel and forgets them.
// Publish afterwards delivers to nobody. Close is idempotent. Subscriptions are
// also released by Unsubscribe; a bus shared per user may outlive them, so
// closing the bus is not required for a subscriber to be reclaimed.
func (b *Bus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, s := range b.subs {
		delete(b.subs, id)
		close(s.ch)
	}
}
