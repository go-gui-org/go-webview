package webview

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type answer struct {
	result any
	err    error
	n      int
}

func (a *answer) reply(result any, err error) {
	a.result, a.err = result, err
	a.n++
}

func TestBridgeHandle(t *testing.T) {
	var b Bridge
	b.Handle("greet", func(args json.RawMessage) (any, error) {
		var p struct{ Name string }
		if err := json.Unmarshal(args, &p); err != nil {
			return nil, err
		}
		return "hello " + p.Name, nil
	})
	var a answer
	b.Call("greet", json.RawMessage(`{"name":"Ada"}`), a.reply)
	if a.n != 1 || a.err != nil || a.result != "hello Ada" {
		t.Fatalf("got %+v", a)
	}
}

func TestBridgeHandleError(t *testing.T) {
	var b Bridge
	want := errors.New("no such file")
	b.Handle("open", func(json.RawMessage) (any, error) { return nil, want })
	var a answer
	b.Call("open", nil, a.reply)
	if a.n != 1 || !errors.Is(a.err, want) {
		t.Fatalf("got %+v", a)
	}
}

func TestBridgeUnknownName(t *testing.T) {
	for _, b := range []*Bridge{nil, {}} {
		var a answer
		b.Call("missing", nil, a.reply)
		if a.n != 1 || a.err == nil || !strings.Contains(a.err.Error(), `"missing"`) {
			t.Fatalf("bridge %v: got %+v", b, a)
		}
	}
}

func TestBridgeEmptyArgsAreNull(t *testing.T) {
	var b Bridge
	var got json.RawMessage
	b.Handle("x", func(args json.RawMessage) (any, error) {
		got = args
		return nil, nil
	})
	var a answer
	b.Call("x", nil, a.reply)
	if string(got) != "null" {
		t.Fatalf("args = %q, want null", got)
	}
}

func TestBridgeAsyncRepliesOnce(t *testing.T) {
	var b Bridge
	var later func(any, error)
	b.HandleAsync("slow", func(_ json.RawMessage, reply func(any, error)) {
		later = reply
	})
	var a answer
	b.Call("slow", nil, a.reply)
	if a.n != 0 {
		t.Fatalf("replied before the handler did: %+v", a)
	}
	done := make(chan struct{})
	go func() {
		later(42, nil)
		later(43, nil)
		close(done)
	}()
	<-done
	if a.n != 1 || a.result != 42 {
		t.Fatalf("got %+v, want one reply with 42", a)
	}
}

func TestBridgeRegisterPanics(t *testing.T) {
	ok := func(json.RawMessage) (any, error) { return nil, nil }
	cases := map[string]func(b *Bridge){
		"empty name":  func(b *Bridge) { b.Handle("", ok) },
		"nil handler": func(b *Bridge) { b.Handle("x", nil) },
		"nil async":   func(b *Bridge) { b.HandleAsync("x", nil) },
		"duplicate": func(b *Bridge) {
			b.Handle("x", ok)
			b.Handle("x", ok)
		},
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("no panic")
				}
			}()
			f(&Bridge{})
		})
	}
}
