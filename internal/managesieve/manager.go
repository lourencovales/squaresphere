// This file holds the Manager: a per-account cache of authenticated ManageSieve
// connections. It keeps at most one connection per account, probes it before
// reuse and reconnects a dead one, so the filter page pays for a dial only on
// the first request after the server or an idle timeout closed the connection.
package managesieve

import (
	"context"
	"errors"
	"sync"
)

// ErrManagerClosed reports that Do was called on a closed Manager.
var ErrManagerClosed = errors.New("managesieve: manager is closed")

// Manager owns at most one authenticated ManageSieve connection per account.
// The filter page is low-traffic, so a single global lock guards the cache:
// probe and dial happen under it, which serializes concurrent first-use dials
// across accounts. That keeps the state machine trivial at the cost of a dial
// blocking another account's first request, which the low traffic never
// notices.
type Manager struct {
	cfg Config

	mu     sync.Mutex
	conns  map[string]*Client
	closed bool
}

// NewManager returns a Manager for servers described by cfg. No connection is
// opened until the first Do.
func NewManager(cfg Config) *Manager {
	return &Manager{cfg: cfg, conns: make(map[string]*Client)}
}

// Do borrows the account's connection and runs fn on it. A cached connection is
// reuse-probed with NOOP; a dead one is discarded and replaced before fn runs.
// When fn fails with a transport error the connection is dropped, so the next
// call reconnects rather than handing out a broken socket again.
func (m *Manager) Do(ctx context.Context, username, password string, fn func(Conn) error) error {
	c, err := m.client(ctx, username, password)
	if err != nil {
		return err
	}
	if err := fn(c); err != nil {
		if errors.Is(err, ErrConn) {
			m.discard(username, c)
		}
		return err
	}
	return nil
}

// client returns the account's live connection, dialling or reconnecting as
// needed.
func (m *Manager) client(ctx context.Context, username, password string) (*Client, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrManagerClosed
	}
	if c := m.conns[username]; c != nil {
		if err := c.noop(ctx); err == nil {
			return c, nil
		}
		delete(m.conns, username)
		_ = c.Close()
	}

	c, err := Dial(ctx, m.cfg, username, password)
	if err != nil {
		return nil, err
	}
	if m.closed {
		_ = c.Close()
		return nil, ErrManagerClosed
	}
	m.conns[username] = c
	return c, nil
}

// discard closes and forgets c when it is still the account's cached
// connection. A connection replaced by a concurrent reconnect is left alone.
func (m *Manager) discard(username string, c *Client) {
	m.mu.Lock()
	if m.conns[username] == c {
		delete(m.conns, username)
	}
	m.mu.Unlock()
	_ = c.Close()
}

// Close closes every cached connection and marks the Manager closed. Do
// afterwards returns ErrManagerClosed. Close is idempotent.
func (m *Manager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	conns := make([]*Client, 0, len(m.conns))
	for _, c := range m.conns {
		conns = append(conns, c)
	}
	clear(m.conns)
	m.mu.Unlock()

	var errs []error
	for _, c := range conns {
		if err := c.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Compile-time proof *Client satisfies the operation surface.
var _ Conn = (*Client)(nil)
