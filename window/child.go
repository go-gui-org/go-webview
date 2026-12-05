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
	maxHeld   int            // bytes of scripts held while no page is ready
	maxHeldN  int            // number of scripts held while no page is ready
	navHold   time.Duration  // how long a Navigate holds scripts without a new page

	mu       sync.Mutex
	url      string   // the page on screen, as far as the engine tells
	page     string   // the page on screen: the engine's word or the last Navigate
	doc      string   // the document that last reported ready
	shown    bool     // that document is still on screen: it has not said gone
	waiting  bool     // scripts wait for a page: the first one, or a Navigate's
	target   string   // the URL they wait for
	stale    []string // URLs of Navigates replaced during this wait
	waitGen  uint64   // counts waits, so an old wait's timer does nothing
	held     []pageScript
	heldSize int
	evals    map[string]string // evals sent to a page by id: their document
	nextReq  uint64
	pending  map[string]chan wire.Msg
	gone     bool // the app closed its end of the pipe
}

func newChild(out *wire.Writer, cfg wire.Config) *child {
	c := &child{
		out:       out,
		cfg:       cfg,
		exit:      os.Exit,
		exitAfter: 5 * time.Second,
		key:       rand.Text(),
		maxHeld:   4 << 20,
		maxHeldN:  1024,
		navHold:   requestTimeout, // as long as the app may take to serve the page
		url:       cfg.URL,
		page:      cfg.URL,
		evals:     make(map[string]string),
		pending:   make(map[string]chan wire.Msg),
	}
	if cfg.Bridge {
		c.startWaitLocked(cfg.URL) // nothing else holds c yet
	}
	return c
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
// page, and end the evals a page that left app:// never answers.
func (c *child) urlChanged(url string) {
	c.mu.Lock()
	c.url = url
	c.page = url
	var answers []wire.Msg
	if !strings.HasPrefix(url, "app:") {
		c.shown = false
		answers = c.endEvalsLocked(wire.CodePageChanged)
		if c.waiting { // the page shown is not app://: no ready will come
			c.waiting, c.stale = false, nil
			answers = append(answers, c.dropHeldLocked(wire.CodeNoBridge)...)
		}
	}
	c.mu.Unlock()
	c.sendAll(answers)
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
		c.pageReady(pm.Doc, pm.URL)
	case "gone":
		c.pageGone(pm.Doc)
	case "call":
		_ = c.out.Send(wire.Msg{Op: wire.OpCall, ID: pm.ID, Name: pm.Name, Data: pm.Data})
	case "evalResult":
		c.mu.Lock()
		delete(c.evals, pm.ID)
		c.mu.Unlock()
		m := wire.Msg{Op: wire.OpEvalResult, ID: pm.ID, Data: pm.Data}
		if pm.Changed {
			m.Data, m.Code = nil, wire.CodePageChanged
		} else if pm.Err != nil {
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
		c.toPage(fixed(script.Emit(m.Name, m.Data)))
	case wire.OpEval:
		switch {
		case m.ID == "" && !c.cfg.Bridge:
			c.toPage(fixed(m.JS)) // a window opened on a non-app:// page
		case m.ID == "":
			c.toPage(fixed(script.Guard(m.JS)))
		default:
			c.toPage(pageScript{
				build:  func(doc string) string { return script.Eval(m.ID, m.JS, doc) },
				size:   len(m.JS) + evalCost,
				evalID: m.ID,
			})
		}
	case wire.OpNavigate:
		c.navigate(m.URL)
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
