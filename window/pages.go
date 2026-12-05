package window

import (
	"log"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-gui-org/go-webview/internal/wire"
)

// evalCost is what a held eval counts against maxHeld beyond its script:
// its record and callback cost something even when the script is empty.
const evalCost = 256

// pageScript is a script for the page: Emit and Eval. It may wait for a
// page that is ready for it, so build makes it for the document it goes to.
type pageScript struct {
	build  func(doc string) string
	size   int
	evalID string // an eval waiting for its result, or ""
}

// fixed is a script that is the same for every document.
func fixed(js string) pageScript {
	return pageScript{build: func(string) string { return js }, size: len(js)}
}

// toPage runs s on the page now, or holds it while scripts wait for a page:
// the first one, or a Navigate's. Without
// a bridge no ready comes, so it runs at once. Held scripts are capped in
// bytes and in number: a page that never gets ready must not grow the
// helper without end.
func (c *child) toPage(s pageScript) {
	c.mu.Lock()
	var answers []wire.Msg
	switch {
	case !c.cfg.Bridge:
		c.run(s.build(""))
	case c.waiting:
		if len(c.held) >= c.maxHeldN || c.heldSize+s.size > c.maxHeld {
			log.Printf("go-webview: %d scripts (%d bytes) wait for the page; dropping one", len(c.held), c.heldSize)
			if s.evalID != "" {
				answers = append(answers, wire.Msg{Op: wire.OpEvalResult, ID: s.evalID,
					Err: "go-webview: too many scripts wait for the page"})
			}
			break
		}
		c.held = append(c.held, s)
		c.heldSize += s.size
	default:
		answers = c.dispatchLocked(s, answers)
	}
	c.mu.Unlock()
	c.sendAll(answers)
}

// dispatchLocked runs s on the page shown. An eval goes on record with the
// document it is meant for. When no app:// page is shown (the last one said
// gone, or the engine reports another URL), an eval is answered at once: its
// script would not run there.
// Under the lock, so nothing sent later overtakes it: run only posts to the
// UI thread.
func (c *child) dispatchLocked(s pageScript, answers []wire.Msg) []wire.Msg {
	if s.evalID != "" {
		if !c.shown || !strings.HasPrefix(c.url, "app:") {
			return append(answers, wire.Msg{Op: wire.OpEvalResult, ID: s.evalID, Code: wire.CodeNoBridge})
		}
		c.evals[s.evalID] = c.doc
	}
	c.run(s.build(c.doc))
	return answers
}

// releaseLocked runs the held scripts on the page shown.
func (c *child) releaseLocked() []wire.Msg {
	var answers []wire.Msg
	for _, s := range c.held {
		answers = c.dispatchLocked(s, answers)
	}
	c.held, c.heldSize = nil, 0
	return answers
}

// dropHeldLocked drops the held scripts: the page they were meant for will
// not get them. Held evals are answered with code.
func (c *child) dropHeldLocked(code string) []wire.Msg {
	var answers []wire.Msg
	for _, s := range c.held {
		if s.evalID != "" {
			answers = append(answers, wire.Msg{Op: wire.OpEvalResult, ID: s.evalID, Code: code})
		}
	}
	if len(c.held) > 0 {
		log.Printf("go-webview: dropped scripts held for a page that did not load: %d", len(c.held))
	}
	c.held, c.heldSize = nil, 0
	return answers
}

// endEvalsLocked answers every eval still waiting for its page with code.
func (c *child) endEvalsLocked(code string) []wire.Msg {
	answers := make([]wire.Msg, 0, len(c.evals))
	for id := range c.evals {
		answers = append(answers, wire.Msg{Op: wire.OpEvalResult, ID: id, Code: code})
	}
	clear(c.evals)
	return answers
}

// pageReady handles a document's ready. A new document ends the evals sent
// to earlier ones, which will not answer, and gets what was held for it.
// While scripts wait for a Navigate's page, a ready from the page of an
// earlier Navigate that this one replaced (it loaded late) releases
// nothing: what is held is not for it. Any other page ends the wait, so a
// page that redirects while it loads still gets the scripts.
func (c *child) pageReady(doc, pageURL string) {
	c.mu.Lock()
	var answers []wire.Msg
	if doc != c.doc {
		answers = c.endEvalsLocked(wire.CodePageChanged)
		c.doc = doc
	}
	c.shown = true
	if c.waiting {
		u := normURL(pageURL)
		if u != normURL(c.target) && slices.Contains(c.stale, u) {
			c.mu.Unlock()
			c.sendAll(answers)
			return
		}
		c.waiting, c.stale = false, nil
	}
	answers = append(answers, c.releaseLocked()...)
	c.mu.Unlock()
	c.sendAll(answers)
}

// pageGone handles a document leaving. Its evals will not answer, and no
// app:// page is shown until the next ready: a page the user reached by a
// link that is not app:// sends nothing at all.
func (c *child) pageGone(doc string) {
	c.mu.Lock()
	var answers []wire.Msg
	if doc == c.doc && c.shown {
		c.shown = false
		answers = c.endEvalsLocked(wire.CodePageChanged)
	}
	c.mu.Unlock()
	c.sendAll(answers)
}

// navigate loads target. Scripts the app sends after it are for the new
// page, so they wait for its ready. Scripts still held were meant for a page
// that is now being replaced (an earlier Navigate's, or the first page that
// never got ready), so they are dropped, never run on the page being left.
// A jump to a fragment of the page shown keeps the document and holds
// nothing.
func (c *child) navigate(target string) {
	c.mu.Lock()
	var answers []wire.Msg
	if c.cfg.Bridge && !sameDocument(c.page, target) {
		answers = c.dropHeldLocked(wire.CodePageChanged)
		if c.waiting {
			c.stale = append(c.stale, normURL(c.target))
		}
		c.startWaitLocked(target)
	}
	c.page = target
	c.mu.Unlock()
	c.sendAll(answers)
	c.eng.Dispatch(func() { c.eng.Navigate(target) })
}

// startWaitLocked makes scripts wait for the page at target. If no ready
// comes within navHold (a page that is not app://, one that never finishes
// loading, a navigation the page cancelled), the wait ends.
func (c *child) startWaitLocked(target string) {
	c.waiting = true
	c.target = target
	c.waitGen++
	gen := c.waitGen
	time.AfterFunc(c.navHold, func() { c.waitTimedOut(gen) })
}

// waitTimedOut drops what was held for a page that never reported ready:
// running it on the page shown could reach the page being left. Its evals
// get "no bridge": no app:// page came up for them.
func (c *child) waitTimedOut(gen uint64) {
	c.mu.Lock()
	if !c.waiting || gen != c.waitGen {
		c.mu.Unlock()
		return
	}
	c.waiting, c.stale = false, nil
	answers := c.dropHeldLocked(wire.CodeNoBridge)
	c.mu.Unlock()
	c.sendAll(answers)
}

// normURL makes two spellings of one page compare equal: no fragment, and
// "/" for an empty path.
func normURL(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	u.Fragment, u.RawFragment = "", ""
	u.Host = strings.ToLower(u.Host)
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String()
}

// sameDocument reports whether loading to from from only jumps to a
// fragment: the engine keeps the document, and no ready comes.
func sameDocument(from, to string) bool {
	base, _, jump := strings.Cut(to, "#")
	if !jump {
		return false
	}
	fromBase, _, _ := strings.Cut(from, "#")
	return fromBase == base
}

func (c *child) sendAll(ms []wire.Msg) {
	for _, m := range ms {
		_ = c.out.Send(m)
	}
}
