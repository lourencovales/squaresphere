// Package plugins is the typed hook bus the webmail's plugin seams dispatch
// through. It is the runtime counterpart of the compile-time Go interfaces
// (seams) ADR-0004 reserves: a seam names where behaviour can be substituted,
// the bus lets registered hooks observe and adjust that behaviour without
// changing the call site.
//
// v1 ships no plugin loading. The bus exists so the seams dispatch through it
// now and a later loader (compile-time blank import, subprocess gRPC, or WASM)
// can register hooks behind the same API. See docs/plugins.md.
//
// The contract mirrors Roundcube's exec_hook, adapted to Go's type system
// (docs/research/04-roundcube-plugin-architecture.md): a hook receives a
// pointer to a typed argument struct it may mutate, and returns an Outcome
// carrying Break (stop remaining handlers) or Abort (stop the handlers and ask
// the caller to abandon the operation). Dispatch is synchronous and ordered in
// registration order.
package plugins

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
)

// Hook names for the seams ADR-0004 reserves. They are the bus keys: a seam
// dispatches exactly one name and registers hooks under the same constant.
const (
	// HookMessageRender runs before the message HTML body is sanitized, so a
	// hook can rewrite it. Abort suppresses the HTML render.
	HookMessageRender = "message.render"
	// HookMessageSend runs after a message is composed but before it is handed
	// to the SMTP transport. Abort cancels the send.
	HookMessageSend = "message.send"
	// HookFolderList runs after a folder source lists the tree and before it is
	// marked selected. Abort suppresses the tree.
	HookFolderList = "folder.list"
	// HookMessageLoad runs when a message is opened for rendering.
	HookMessageLoad = "message.load"
	// HookLoginAfter runs after a successful login.
	HookLoginAfter = "login_after"
	// HookSettingsRender runs when the settings page is rendered.
	HookSettingsRender = "settings.render"
)

// Outcome is the flow-control value a hook returns.
//
// Zero means "continue": the next handler runs and the caller proceeds. Break
// stops the remaining handlers for this dispatch; anything an earlier handler
// mutated is kept. Abort additionally tells the caller to abandon the guarded
// operation. When both are set Abort wins.
type Outcome struct {
	// Break stops dispatching remaining handlers for this hook invocation.
	Break bool
	// Abort asks the caller to abandon the operation the hook guards.
	Abort bool
}

// Handler is one typed hook. It receives the dispatch context and a pointer to
// the hook's argument struct, which it may mutate in place. The Outcome steers
// dispatch; returning the zero value continues.
type Handler[T any] func(ctx context.Context, args *T) Outcome

// Bus is a concurrency-safe registry of typed hooks. The zero value is ready to
// use.
//
// A hook name is bound to one argument type by its first registration. Dispatch
// snapshots the handler list before running it, so registering or
// unregistering during a dispatch affects later dispatches only and never
// deadlocks. Handlers therefore run in registration order and a dispatch is
// unaffected by concurrent registry changes.
type Bus struct {
	mu    sync.RWMutex
	hooks map[string]any
	next  atomic.Uint64
}

// hook is the typed registry entry for one hook name: the handlers in
// registration order. Storing it as any in Bus.hooks keeps the argument type
// without a runtime type check at dispatch.
type hook[T any] struct {
	regs []registration[T]
}

// registration is one handler and the id its unregister closure removes.
type registration[T any] struct {
	id uint64
	h  Handler[T]
}

// NewBus returns an empty hook bus.
func NewBus() *Bus {
	return &Bus{hooks: make(map[string]any)}
}

// Register adds h as a handler for the named hook, returning an unregister
// function that removes exactly this registration. Calling it more than once is
// safe.
//
// The first registration for a hook fixes its argument type. Registering a
// handler whose argument type differs is a programming error and returns an
// error rather than a hook that silently never runs.
func Register[T any](b *Bus, name string, h Handler[T]) (unregister func(), err error) {
	if name == "" {
		return nil, fmt.Errorf("plugins: register: empty hook name")
	}
	if h == nil {
		return nil, fmt.Errorf("plugins: register %q: nil handler", name)
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.hooks == nil {
		b.hooks = make(map[string]any)
	}
	if existing, ok := b.hooks[name]; ok {
		if _, ok := existing.(*hook[T]); !ok {
			return nil, fmt.Errorf("plugins: register %q: argument type does not match the hook's existing registrations", name)
		}
	}
	list, _ := b.hooks[name].(*hook[T])
	if list == nil {
		list = &hook[T]{}
		b.hooks[name] = list
	}

	id := b.next.Add(1)
	list.regs = append(list.regs, registration[T]{id: id, h: h})
	// The closure captures the typed list, so it stays correct even if the
	// name is later rebound to a different argument type.
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		list.regs = slices.DeleteFunc(list.regs, func(r registration[T]) bool { return r.id == id })
	}, nil
}

// Dispatch runs the handlers registered for name in registration order,
// passing args to each. It returns the combined Outcome: Abort if any handler
// aborted, otherwise Break if any handler broke, otherwise the zero value.
//
// A nil bus, an unknown hook name, or a canceled context dispatches nothing and
// returns the zero value.
func Dispatch[T any](b *Bus, ctx context.Context, name string, args *T) Outcome {
	if b == nil {
		return Outcome{}
	}

	b.mu.RLock()
	list, _ := b.hooks[name].(*hook[T])
	if list == nil {
		b.mu.RUnlock()
		return Outcome{}
	}
	regs := slices.Clone(list.regs)
	b.mu.RUnlock()

	for _, reg := range regs {
		if ctx.Err() != nil {
			return Outcome{}
		}
		switch out := reg.h(ctx, args); {
		case out.Abort:
			return Outcome{Abort: true}
		case out.Break:
			return Outcome{Break: true}
		}
	}
	return Outcome{}
}
