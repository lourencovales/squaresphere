package server

import (
	"context"
	"net/mail"
	"strings"

	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// IdentityStore persists the per-user send-as identities the compose and
// settings handlers read and write through. It is a seam: handler tests
// substitute a fake, and the production store is *store.Store.
type IdentityStore interface {
	ListIdentities(ctx context.Context, userID int64) ([]store.Identity, error)
	SaveIdentity(ctx context.Context, id store.Identity) (store.Identity, error)
	DeleteIdentity(ctx context.Context, userID, id int64) error
}

// WithIdentities supplies the identity store. A server built without it offers
// only the session account's own address and refuses identity edits.
func WithIdentities(ids IdentityStore) Option {
	return func(s *Server) { s.identities = ids }
}

// Compile-time proof the Postgres store satisfies the seam.
var _ IdentityStore = (*store.Store)(nil)

// accountIdentity is the implicit identity for the session's own address: it
// has no display name and no Reply-To, so a user with no stored identities
// sends exactly as the account always has.
func accountIdentity(address string) store.Identity {
	return store.Identity{Address: address}
}

// userIdentities loads user's stored identities. A server built without an
// identity store has none, so the account identity is all there is.
func (s *Server) userIdentities(ctx context.Context, user *AuthUser) ([]store.Identity, error) {
	if s.identities == nil {
		return nil, nil
	}
	return s.identities.ListIdentities(ctx, user.ID)
}

// identityOption is one option of the compose form's From select.
type identityOption struct {
	// Address is the option's value: the identity's bare From address.
	Address string
	// Label is the human-readable text: "Name <address>" when the identity
	// carries a display name, the bare address otherwise.
	Label string
	// Selected marks the identity currently chosen for the message.
	Selected bool
}

// identityOptions builds the compose From select: the account's own address
// first, then each stored identity that address does not already cover, so the
// select never offers the same address twice. selected names the option to mark
// as chosen.
func identityOptions(account string, stored []store.Identity, selected string) []identityOption {
	selected = strings.ToLower(strings.TrimSpace(selected))
	seen := map[string]bool{}
	var out []identityOption
	add := func(id store.Identity) {
		key := strings.ToLower(strings.TrimSpace(id.Address))
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, identityOption{
			Address:  id.Address,
			Label:    identityLabel(id),
			Selected: key == selected,
		})
	}
	add(accountIdentity(account))
	for _, id := range stored {
		add(id)
	}
	return out
}

// identityLabel renders an identity as select text, preferring the display name
// when it has one.
func identityLabel(id store.Identity) string {
	address := strings.TrimSpace(id.Address)
	name := strings.TrimSpace(id.DisplayName)
	if name == "" {
		return address
	}
	return name + " <" + address + ">"
}

// identityAddress converts an identity into the net/mail address the compose
// writer renders, carrying its display name.
func identityAddress(id store.Identity) *mail.Address {
	return &mail.Address{Name: id.DisplayName, Address: id.Address}
}

// selectedIdentity resolves the identity behind a compose From submission: the
// stored identity whose address matches chosen (case-insensitively), else the
// account identity. An unknown or empty choice therefore falls back to the
// session account rather than sending as an arbitrary address.
func selectedIdentity(account string, stored []store.Identity, chosen string) store.Identity {
	chosen = strings.ToLower(strings.TrimSpace(chosen))
	if chosen != "" {
		for _, id := range stored {
			if strings.ToLower(strings.TrimSpace(id.Address)) == chosen {
				return id
			}
		}
	}
	return accountIdentity(account)
}

// receivedIdentity resolves the identity a message arrived on: the first stored
// identity whose address is among received, else the account identity. received
// are the addresses the original message was addressed to (its To and Cc), so a
// reply or reply-all that landed on an alias is sent as that alias.
func receivedIdentity(account string, stored []store.Identity, received []string) store.Identity {
	wanted := make(map[string]bool, len(received))
	for _, addr := range received {
		wanted[strings.ToLower(strings.TrimSpace(addr))] = true
	}
	for _, id := range stored {
		if wanted[strings.ToLower(strings.TrimSpace(id.Address))] {
			return id
		}
	}
	return accountIdentity(account)
}

// receivedAddresses collects the bare addresses a message was addressed to, for
// receivedIdentity selection: the original To followed by its Cc.
func receivedAddresses(to, cc []*mail.Address) []string {
	out := make([]string, 0, len(to)+len(cc))
	for _, group := range [][]*mail.Address{to, cc} {
		for _, a := range group {
			if a == nil {
				continue
			}
			if addr := strings.TrimSpace(a.Address); addr != "" {
				out = append(out, addr)
			}
		}
	}
	return out
}
