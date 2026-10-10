package server

import (
	"context"

	"git.assilvestrar.club/lourenco/webmail/internal/managesieve"
)

// PoolFilterStore is the production FilterStore: it runs each operation over
// the account's cached, reconnectable ManageSieve connection, so the filter
// page reuses one authenticated session instead of dialling per request.
type PoolFilterStore struct {
	manager *managesieve.Manager
}

// NewPoolFilterStore adapts the ManageSieve connection manager to the
// FilterStore seam. The manager owns connection lifetime; the store only
// borrows a connection for each call.
func NewPoolFilterStore(manager *managesieve.Manager) *PoolFilterStore {
	return &PoolFilterStore{manager: manager}
}

// Load lists the account's scripts and fetches the selected one over a single
// borrowed connection.
func (s *PoolFilterStore) Load(ctx context.Context, username, password, selected string) (FilterSnapshot, error) {
	var snap FilterSnapshot
	err := s.manager.Do(ctx, username, password, func(c managesieve.Conn) error {
		snap.Extensions = c.Capabilities().SieveExtensions()
		scripts, err := c.ListScripts(ctx)
		if err != nil {
			return err
		}
		snap.Scripts = scripts
		snap.Selected = selectScript(scripts, selected)
		if snap.Selected == "" {
			return nil
		}
		content, err := c.GetScript(ctx, snap.Selected)
		if err != nil {
			return err
		}
		snap.Content = content
		return nil
	})
	return snap, err
}

// Save stores a script over the account's connection.
func (s *PoolFilterStore) Save(ctx context.Context, username, password, name, content string) (string, error) {
	var warnings string
	err := s.manager.Do(ctx, username, password, func(c managesieve.Conn) error {
		var err error
		warnings, err = c.PutScript(ctx, name, content)
		return err
	})
	return warnings, err
}

// Check validates a script over the account's connection.
func (s *PoolFilterStore) Check(ctx context.Context, username, password, content string) (string, error) {
	var warnings string
	err := s.manager.Do(ctx, username, password, func(c managesieve.Conn) error {
		var err error
		warnings, err = c.CheckScript(ctx, content)
		return err
	})
	return warnings, err
}

// Activate makes a script active over the account's connection.
func (s *PoolFilterStore) Activate(ctx context.Context, username, password, name string) error {
	return s.manager.Do(ctx, username, password, func(c managesieve.Conn) error {
		return c.SetActive(ctx, name)
	})
}

// Delete removes a script over the account's connection.
func (s *PoolFilterStore) Delete(ctx context.Context, username, password, name string) error {
	return s.manager.Do(ctx, username, password, func(c managesieve.Conn) error {
		return c.DeleteScript(ctx, name)
	})
}

// selectScript chooses which script the editor opens: the requested one when it
// exists, else the active script, else the first. It returns "" only when the
// account has no scripts.
func selectScript(scripts []managesieve.ScriptInfo, selected string) string {
	for _, sc := range scripts {
		if sc.Name == selected {
			return selected
		}
	}
	for _, sc := range scripts {
		if sc.Active {
			return sc.Name
		}
	}
	if len(scripts) > 0 {
		return scripts[0].Name
	}
	return ""
}

// Compile-time proof the adapter satisfies the seam.
var _ FilterStore = (*PoolFilterStore)(nil)
