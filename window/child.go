package window

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-gui-org/go-webview/internal/script"
	"github.com/go-gui-org/go-webview/internal/wire"
)

// postName is the native function the page script posts through.
const postName = "__goguiPost"

// requestTimeout bounds how long the helper's UI thread waits for the app
// to answer an app:// request.
const requestTimeout = 30 * time.Second

// engine is the part of a glaze web view the helper's logic drives, so the
// logic can be tested without a web engine.
type engine interface {
	Dispatch(func())
	Eval(js string)
	Navigate(url string)
	Raise()
	Terminate()
}

// child is the helper side: it relays between the page and the app.
type child struct {
	out       *wire.Writer
	cfg       wire.Config
	eng       engine
	exit      func(code int) // os.Exit; a test replaces it
	exitAfter time.Duration  // how long Terminate may take before exit
	key       string         // the bearer token every message from the page carries

	mu      sync.Mutex
	url     string // the page on screen, as far as the engine tells
	ready   bool   // the page script has run and its listeners are set
	held    []string
	nextReq uint64
	pending map[string]chan wire.Msg
	gone    bool // the app closed its end of the pipe
}

func newChild(out *wire.Writer, cfg wire.Config) *child {
	return &child{
		out:       out,
		cfg:       cfg,
		exit:      os.Exit,
		exitAfter: 5 * time.Second,
		key:       rand.Text(),
		url:       cfg.URL,
		pending:   make(map[string]chan wire.Msg),
	}
}

// request asks the app to answer an app:// request and waits for it. It
// runs on the engine's UI thread, which the wait blocks.
func (c *child) request(url string) (status int, mime string, body []byte) {
	ch := make(chan wire.Msg, 1)
	c.mu.Lock()
	if c.gone {
		c.mu.Unlock()
		return http.StatusBadGateway, "", nil
	}
	c.nextReq++
	id := "r" + strconv.FormatUint(c.nextReq, 10)
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	if err := c.out.Send(wire.Msg{Op: wire.OpRequest, ID: id, URL: url}); err != nil {
		return http.StatusBadGateway, "", nil
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return http.StatusBadGateway, "", nil
		}
		return m.Status, m.MIME, m.Body
	case <-time.After(requestTimeout):
		log.Printf("no answer for %s", url)
		return http.StatusGatewayTimeout, "", nil
	}
}

// urlChanged records the page on screen. Engines that report it (macOS,
// Linux) let the helper refuse posts from a page that is not an app://
// page.
func (c *child) urlChanged(url string) {
	c.mu.Lock()
	c.url = url
	c.mu.Unlock()
}

// fromPage handles one message the page script posted. Messages without
// the window's token are dropped: they come from a page or an iframe that
// is not the app's, which can reach the native function but never got the
// page script. The URL check adds to that where the engine reports URLs.
func (c *child) fromPage(raw string) {
	c.mu.Lock()
	onApp := c.cfg.Bridge && strings.HasPrefix(c.url, "app:")
	c.mu.Unlock()
	if !onApp {
		return
	}
	var pm script.PageMsg
	if err := json.Unmarshal([]byte(raw), &pm); err != nil {
		return
	}
	if subtle.ConstantTimeCompare([]byte(pm.Key), []byte(c.key)) != 1 {
		return
	}
	switch pm.Op {
	case "ready":
		// Under the lock, so nothing sent after ready can overtake what was
		// held. run only posts to the UI thread; it does not wait.
		c.mu.Lock()
		c.ready = true
		for _, js := range c.held {
			c.run(js)
		}
		c.held = nil
		c.mu.Unlock()
	case "call":
		_ = c.out.Send(wire.Msg{Op: wire.OpCall, ID: pm.ID, Name: pm.Name, Data: pm.Data})
	case "evalResult":
		m := wire.Msg{Op: wire.OpEvalResult, ID: pm.ID, Data: pm.Data}
		if pm.Err != nil {
			m.Data = nil
			m.Err = *pm.Err
			if m.Err == "" {
				m.Err = "error"
			}
		}
		_ = c.out.Send(m)
	}
}

// readParent handles the app's messages until it closes the pipe.
func (c *child) readParent(in *wire.Reader) {
	for {
		m, err := in.Next()
		if err != nil {
			break
		}
		c.handle(m)
	}
	// The app closed the pipe or died: close the window. If the engine
	// does not end in time, exit anyway.
	c.mu.Lock()
	c.gone = true
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.mu.Unlock()
	c.eng.Terminate()
	time.AfterFunc(c.exitAfter, func() { c.exit(2) })
}

func (c *child) handle(m wire.Msg) {
	switch m.Op {
	case wire.OpResponse:
		c.mu.Lock()
		ch := c.pending[m.ID]
		delete(c.pending, m.ID)
		c.mu.Unlock()
		if ch != nil {
			ch <- m
		}
	case wire.OpReply:
		c.run(script.Settle(m.ID, m.Data, m.Err))
	case wire.OpEmit:
		c.runWhenReady(script.Emit(m.Name, m.Data))
	case wire.OpEval:
		switch {
		case m.ID == "" && !c.cfg.Bridge:
			c.runWhenReady(m.JS) // a window opened on a non-app:// page
		case m.ID == "":
			c.runWhenReady(script.Guard(m.JS))
		default:
			c.runWhenReady(script.Eval(m.ID, m.JS))
		}
	case wire.OpNavigate:
		c.eng.Dispatch(func() { c.eng.Navigate(m.URL) })
	case wire.OpRaise:
		c.eng.Dispatch(c.eng.Raise)
	case wire.OpClose:
		c.eng.Terminate()
	}
}

// run evaluates js in the page, on the UI thread.
func (c *child) run(js string) {
	c.eng.Dispatch(func() { c.eng.Eval(js) })
}

// runWhenReady holds js until the page has loaded, then runs it. Without a
// bridge no ready comes, so it runs at once.
func (c *child) runWhenReady(js string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cfg.Bridge && !c.ready {
		c.held = append(c.held, js)
		return
	}
	c.run(js)
}
