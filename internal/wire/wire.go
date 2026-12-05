// Package wire is the protocol between an app and its web window helper:
// one JSON object per line, over the helper's stdin (app to helper) and
// stdout (helper to app). The pipes are anonymous: they have no name or
// address, and only the two processes hold them.
package wire

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"sync"
)

// Ops from the app to the helper.
const (
	OpInit     = "init"     // first message: Config
	OpResponse = "response" // answer to OpRequest: ID, Status, MIME, Body
	OpReply    = "reply"    // answer to OpCall: ID, Data or Err
	OpEmit     = "emit"     // Name, Data for gogui.on listeners
	OpEval     = "eval"     // ID (empty: no result wanted), JS
	OpNavigate = "navigate" // URL
	OpRaise    = "raise"    // bring the window to the front
	OpClose    = "close"    // close the window and exit
)

// Ops from the helper to the app.
const (
	OpOpened     = "opened"     // the window is up
	OpRequest    = "request"    // an app:// request: ID, URL
	OpCall       = "call"       // gogui.call: ID, Name, Data (args)
	OpEvalResult = "evalResult" // ID, Data or Err or Code
	OpError      = "error"      // Err: the helper could not start its window
	OpClosed     = "closed"     // the window is gone; the helper exits next
)

// Codes for an OpEvalResult that has no result from the page.
const (
	CodePageChanged = "pageChanged" // the page changed before the result came
	CodeNoBridge    = "noBridge"    // the page shown is not an app:// page
)

// Msg is one line. Fields unused by an op stay empty.
type Msg struct {
	Op     string          `json:"op"`
	ID     string          `json:"id,omitempty"`
	Name   string          `json:"name,omitempty"`
	URL    string          `json:"url,omitempty"`
	JS     string          `json:"js,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
	Err    string          `json:"err,omitempty"`
	Code   string          `json:"code,omitempty"` // why an eval has no result
	Status int             `json:"status,omitempty"`
	MIME   string          `json:"mime,omitempty"`
	Body   []byte          `json:"body,omitempty"`
	Config *Config         `json:"config,omitempty"`
}

// Config is what the helper needs to open its window.
type Config struct {
	URL       string `json:"url"`
	Title     string `json:"title,omitempty"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Bridge    bool   `json:"bridge,omitempty"`
	Debug     bool   `json:"debug,omitempty"`
	Accessory bool   `json:"accessory,omitempty"`
	// Position is where the content area's top-left corner opens, in OS
	// desktop units; nil lets the OS place the window.
	Position *Point `json:"position,omitempty"`
}

// Point is a position in OS desktop units.
type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Writer sends messages. It is safe for concurrent use.
type Writer struct {
	mu  sync.Mutex
	enc *json.Encoder
}

// NewWriter returns a Writer on w.
func NewWriter(w io.Writer) *Writer {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return &Writer{enc: enc}
}

// Send writes m as one line.
func (w *Writer) Send(m Msg) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.enc.Encode(m)
}

// Reader reads messages. Lines that are not a message (a library printing
// to the helper's stdout) are passed to Noise, if set, and skipped.
type Reader struct {
	r     *bufio.Reader
	Noise func(line []byte)
}

// NewReader returns a Reader on r.
func NewReader(r io.Reader) *Reader {
	return &Reader{r: bufio.NewReader(r)}
}

// Next returns the next message. It returns io.EOF when the other side has
// closed its end.
func (r *Reader) Next() (Msg, error) {
	for {
		line, err := r.r.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var m Msg
			if json.Unmarshal(trimmed, &m) == nil && m.Op != "" {
				return m, nil
			}
			if r.Noise != nil {
				r.Noise(trimmed)
			}
		}
		if err != nil {
			return Msg{}, err
		}
	}
}
