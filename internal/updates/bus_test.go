package updates

import (
	"runtime"
	"testing"
	"time"
)

// TestBusDeliversToEverySubscriber proves Publish fans an event out to all
// current subscribers with their payload intact.
func TestBusDeliversToEverySubscriber(t *testing.T) {
	bus := NewBus()
	first := bus.Subscribe(1)
	second := bus.Subscribe(1)
	t.Cleanup(first.Unsubscribe)
	t.Cleanup(second.Unsubscribe)

	want := Event{Mailbox: "INBOX", Kind: KindNew, NumMessages: 3}
	bus.Publish(want)

	for name, sub := range map[string]*Subscription{"first": first, "second": second} {
		select {
		case got := <-sub.Events():
			if got != want {
				t.Errorf("%s subscriber got %+v, want %+v", name, got, want)
			}
		case <-time.After(time.Second):
			t.Errorf("%s subscriber received nothing", name)
		}
	}
}

// TestBusUnsubscribeStopsDelivery proves Unsubscribe removes the subscriber,
// closes its channel, and leaves Publish a no-op for it.
func TestBusUnsubscribeStopsDelivery(t *testing.T) {
	bus := NewBus()
	sub := bus.Subscribe(1)

	sub.Unsubscribe()
	if _, ok := <-sub.Events(); ok {
		t.Error("Events channel is open after Unsubscribe; want it closed")
	}
	// A second Unsubscribe must not close the channel twice (which would panic).
	sub.Unsubscribe()

	// Publishing after the subscriber left must neither panic nor reach anyone.
	bus.Publish(Event{Mailbox: "INBOX", Kind: KindNew})

	bus.mu.Lock()
	subs := len(bus.subs)
	bus.mu.Unlock()
	if subs != 0 {
		t.Errorf("bus holds %d subscribers after Unsubscribe, want 0", subs)
	}
}

// TestBusCloseEndsSubscriptions proves Close releases every subscriber, closes
// their channels, and is idempotent, with Publish afterwards a no-op.
func TestBusCloseEndsSubscriptions(t *testing.T) {
	bus := NewBus()
	sub := bus.Subscribe(1)

	bus.Close()
	bus.Close()                                             // idempotent
	bus.Publish(Event{Mailbox: "INBOX", Kind: KindExpunge}) // must not panic

	if _, ok := <-sub.Events(); ok {
		t.Error("Events channel is open after Close; want it closed")
	}
	// Unsubscribe after Close must not close the channel twice.
	sub.Unsubscribe()
}

// TestBusPublishDoesNotBlockOnSlowSubscriber proves a subscriber that never
// reads cannot stall the publisher: Publish drops once the buffer is full and
// returns immediately, and the buffered events are still delivered.
func TestBusPublishDoesNotBlockOnSlowSubscriber(t *testing.T) {
	bus := NewBus()
	sub := bus.Subscribe(2)
	t.Cleanup(sub.Unsubscribe)

	done := make(chan struct{})
	go func() {
		for i := range 5 {
			bus.Publish(Event{Mailbox: "INBOX", Kind: KindNew, NumMessages: uint32(i)})
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Publish blocked on a subscriber that was not reading")
	}

	if got := len(sub.Events()); got != 2 {
		t.Errorf("buffered events = %d, want 2 (the rest dropped)", got)
	}
}

// TestBusLeavesNoSubscribersOrGoroutines proves repeated subscribe/unsubscribe
// cycles reclaim their subscribers and that the bus itself starts no
// goroutines.
func TestBusLeavesNoSubscribersOrGoroutines(t *testing.T) {
	baseline := runtime.NumGoroutine()
	bus := NewBus()

	for range 100 {
		s := bus.Subscribe(1)
		bus.Publish(Event{Mailbox: "INBOX", Kind: KindFlags, SeqNum: 1})
		s.Unsubscribe()
	}
	bus.Close()

	bus.mu.Lock()
	subs := len(bus.subs)
	bus.mu.Unlock()
	if subs != 0 {
		t.Errorf("bus holds %d subscribers after 100 cycles, want 0", subs)
	}

	deadline := time.Now().Add(time.Second)
	for runtime.NumGoroutine() > baseline && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > baseline {
		t.Errorf("goroutines = %d, want <= %d: the bus leaked one", got, baseline)
	}
}
