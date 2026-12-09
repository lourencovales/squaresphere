// This file holds the TLS material shared by the fake IMAP and SMTP servers and
// the small in-memory persistence fakes the client seams are driven with. Every
// certificate is generated fresh per test and trusted only by the matching
// client config, so nothing here touches the system trust store or the network.
package faketier

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	webimap "git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// selfSignedTLS builds a self-signed certificate for 127.0.0.1 and returns the
// server config presenting it plus the client config that trusts exactly it.
// ServerName is pinned to 127.0.0.1 so verification matches the loopback IP.
func selfSignedTLS(t *testing.T) (serverTLS, clientTLS *tls.Config) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("key pair: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(certPEM)
	return &tls.Config{Certificates: []tls.Certificate{cert}},
		&tls.Config{RootCAs: pool, ServerName: "127.0.0.1"}
}

// atoiPort parses a listener port, failing the test on an unexpected value.
func atoiPort(t *testing.T, port string) int {
	t.Helper()
	n, err := strconv.Atoi(port)
	if err != nil {
		t.Fatalf("parse port %q: %v", port, err)
	}
	return n
}

// memEnvelopes is an in-memory EnvelopeWriter, IndexStore and EnvelopeDeleter,
// standing in for internal/cache's Postgres repositories so the sync, delete and
// flag flows run hermetically. It is safe for concurrent use.
type memEnvelopes struct {
	mu   sync.Mutex
	rows map[memEnvelopeKey]webimap.EnvelopeRecord
}

type memEnvelopeKey struct {
	userID  int64
	mailbox string
	uid     uint32
}

// newMemEnvelopes returns an empty in-memory envelope store.
func newMemEnvelopes() *memEnvelopes {
	return &memEnvelopes{rows: make(map[memEnvelopeKey]webimap.EnvelopeRecord)}
}

func (m *memEnvelopes) Upsert(_ context.Context, record webimap.EnvelopeRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[memEnvelopeKey{record.UserID, record.Mailbox, record.UID}] = record
	return nil
}

func (m *memEnvelopes) UpsertBatch(_ context.Context, records []webimap.EnvelopeRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, record := range records {
		m.rows[memEnvelopeKey{record.UserID, record.Mailbox, record.UID}] = record
	}
	return nil
}

func (m *memEnvelopes) DeleteMailbox(_ context.Context, userID int64, mailbox string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var deleted int64
	for k := range m.rows {
		if k.userID == userID && k.mailbox == mailbox {
			delete(m.rows, k)
			deleted++
		}
	}
	return deleted, nil
}

// Delete removes one cached row keyed by UID, the EnvelopeDeleter seam the
// delete flow calls.
func (m *memEnvelopes) Delete(_ context.Context, userID int64, mailbox string, _ uint32, uid uint32) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rows, memEnvelopeKey{userID, mailbox, uid})
	return nil
}

// list returns the mailbox's cached records newest-first by UID, matching the
// cache repository's List ordering for a test's assertions.
func (m *memEnvelopes) list(userID int64, mailbox string) []webimap.EnvelopeRecord {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []webimap.EnvelopeRecord
	for k, v := range m.rows {
		if k.userID == userID && k.mailbox == mailbox {
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b webimap.EnvelopeRecord) int { return int(b.UID) - int(a.UID) })
	return out
}

// memIndex is an in-memory IndexStore. A missing row reports ErrNotIndexed, so
// sync treats it as a cold first sync, exactly as the Postgres adapter does.
type memIndex struct {
	mu    sync.Mutex
	state map[memEnvelopeKey]webimap.MailboxState
}

func newMemIndex() *memIndex {
	return &memIndex{state: make(map[memEnvelopeKey]webimap.MailboxState)}
}

func (m *memIndex) Get(_ context.Context, userID int64, mailbox string) (webimap.MailboxState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok := m.state[memEnvelopeKey{userID: userID, mailbox: mailbox}]
	if !ok {
		return webimap.MailboxState{}, webimap.ErrNotIndexed
	}
	return state, nil
}

func (m *memIndex) Update(_ context.Context, state webimap.MailboxState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state[memEnvelopeKey{userID: state.UserID, mailbox: state.Mailbox}] = state
	return nil
}

// RecordExpunged subtracts n from the mailbox's cached count, the ExpungeRecorder
// seam a delete and a move call. It mirrors the production column: a missing row
// is not an error and the count cannot go below zero.
func (m *memIndex) RecordExpunged(_ context.Context, userID int64, mailbox string, n uint32) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := memEnvelopeKey{userID: userID, mailbox: mailbox}
	state, ok := m.state[key]
	if !ok {
		return nil
	}
	state.Exists -= min(n, state.Exists)
	m.state[key] = state
	return nil
}

// Invalidate drops the mailbox's index row, the MailboxIndex seam the move flow
// calls so the destination cold-syncs on its next open and learns the UIDs the
// server assigned. Dropping a row that is not there is not an error.
func (m *memIndex) Invalidate(_ context.Context, userID int64, mailbox string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.state, memEnvelopeKey{userID: userID, mailbox: mailbox})
	return nil
}
