package wire

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	in := []Msg{
		{Op: OpInit, Config: &Config{URL: "app://local/", Width: 800, Height: 600, Bridge: true}},
		{Op: OpResponse, ID: "r1", Status: 200, MIME: "text/html", Body: []byte("<p>a & b</p>\n\x00")},
		{Op: OpCall, ID: "p-1", Name: "greet", Data: json.RawMessage(`{"name":"Ada"}`)},
	}
	for _, m := range in {
		if err := w.Send(m); err != nil {
			t.Fatal(err)
		}
	}
	if n := strings.Count(buf.String(), "\n"); n != len(in) {
		t.Fatalf("%d lines for %d messages", n, len(in))
	}
	r := NewReader(&buf)
	for i, want := range in {
		got, err := r.Next()
		if err != nil {
			t.Fatalf("message %d: %v", i, err)
		}
		gj, _ := json.Marshal(got)
		wj, _ := json.Marshal(want)
		if !bytes.Equal(gj, wj) {
			t.Fatalf("message %d:\n got %s\nwant %s", i, gj, wj)
		}
	}
	if _, err := r.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("after the last message: %v, want EOF", err)
	}
}

func TestReaderSkipsNoise(t *testing.T) {
	src := "Gtk-WARNING: something\n\n{\"op\":\"opened\"}\n{\"no\":\"op\"}\n{\"op\":\"closed\"}"
	r := NewReader(strings.NewReader(src))
	var noise []string
	r.Noise = func(line []byte) { noise = append(noise, string(line)) }
	for _, want := range []string{OpOpened, OpClosed} {
		m, err := r.Next()
		if err != nil || m.Op != want {
			t.Fatalf("got %+v, %v; want op %q", m, err, want)
		}
	}
	if _, err := r.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("want EOF, got %v", err)
	}
	if len(noise) != 2 {
		t.Fatalf("noise = %q, want the warning and the op-less object", noise)
	}
}

func TestReaderLongLine(t *testing.T) {
	var buf bytes.Buffer
	body := bytes.Repeat([]byte("x"), 4<<20) // longer than bufio.Scanner's limit
	if err := NewWriter(&buf).Send(Msg{Op: OpResponse, Body: body}); err != nil {
		t.Fatal(err)
	}
	m, err := NewReader(&buf).Next()
	if err != nil || !bytes.Equal(m.Body, body) {
		t.Fatalf("long body did not survive: %v", err)
	}
}
