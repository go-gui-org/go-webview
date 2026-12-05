package webview

import (
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
)

// HandlerFunc answers gogui.call(name, args) from a page. args is the JSON
// the page passed ("null" when it passed nothing). The result is encoded
// with encoding/json and resolves the page's promise; a non-nil error
// rejects it with the error text.
//
// It runs on go-gui's main thread and blocks frames while it runs: keep it
// fast, and use [Bridge.HandleAsync] for slow work.
type HandlerFunc func(args json.RawMessage) (any, error)

// AsyncHandlerFunc answers a call later. It runs on go-gui's main thread,
// like a [HandlerFunc], but answers through reply instead of returning. A
// handler that does slow work starts a goroutine and calls reply from it:
// reply is safe from any goroutine. Only the first reply counts. A handler
// that never calls reply leaves the page's promise pending.
type AsyncHandlerFunc func(args json.RawMessage, reply func(result any, err error))

// Bridge maps call names to handlers. The zero value is ready to use. A
// Bridge may be shared by several web windows; it is safe for concurrent
// use.
type Bridge struct {
	mu       sync.RWMutex
	handlers map[string]AsyncHandlerFunc
}

// Handle registers h for name. It panics if name is empty, h is nil, or
// name already has a handler.
func (b *Bridge) Handle(name string, h HandlerFunc) {
	if h == nil {
		panic("webview: Handle " + name + " with a nil handler")
	}
	b.HandleAsync(name, func(args json.RawMessage, reply func(any, error)) {
		reply(h(args))
	})
}

// HandleAsync registers h for name. It panics if name is empty, h is nil,
// or name already has a handler.
func (b *Bridge) HandleAsync(name string, h AsyncHandlerFunc) {
	if name == "" {
		panic("webview: Handle with an empty name")
	}
	if h == nil {
		panic("webview: HandleAsync " + name + " with a nil handler")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, dup := b.handlers[name]; dup {
		panic("webview: a handler for " + name + " is already registered")
	}
	if b.handlers == nil {
		b.handlers = make(map[string]AsyncHandlerFunc)
	}
	b.handlers[name] = h
}

// Call runs the handler for name, as a mode does for a page's gogui.call.
// It is also how a test drives handlers without a web engine. reply is
// called once: with the handler's answer, or with an error when name has
// no handler. Call runs the handler on the calling goroutine. A nil Bridge
// has no handlers.
func (b *Bridge) Call(name string, args json.RawMessage, reply func(result any, err error)) {
	var h AsyncHandlerFunc
	if b != nil {
		b.mu.RLock()
		h = b.handlers[name]
		b.mu.RUnlock()
	}
	if h == nil {
		reply(nil, fmt.Errorf("webview: no handler for %q", name))
		return
	}
	if len(args) == 0 {
		args = json.RawMessage("null")
	}
	var done atomic.Bool
	h(args, func(result any, err error) {
		if done.CompareAndSwap(false, true) {
			reply(result, err)
		}
	})
}
