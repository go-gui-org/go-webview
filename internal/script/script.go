// Package script holds the page side of the bridge, shared by every mode,
// and builds the JavaScript a mode runs to answer the page.
package script

import (
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed bridge.js
var bridgeJS string

// Bridge returns the script that defines window.gogui. post is the global
// function the mode provides for messages from the page: it takes one JSON
// string, {op, id, name, data, err, key, doc, url, changed}, where op is
// "call", "evalResult", "ready" or "gone". doc names the document that
// sent ready or gone, url is its address on ready; changed marks an eval
// meant for an earlier document. key is the window's bearer token, which every message
// carries: the mode drops a message without it. Only app:// pages get the
// script, so a remote page or a remote iframe can reach post but has no
// token. Scripts on app:// pages can read it; they are trusted.
// key must be letters and digits only.
func Bridge(post, key string) string {
	return strings.NewReplacer("%POST%", post, "%KEY%", key).Replace(bridgeJS)
}

// PageMsg is one message from the page.
type PageMsg struct {
	Op   string          `json:"op"`
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Data json.RawMessage `json:"data"`
	Err  *string         `json:"err"`
	Key  string          `json:"key"`
	// Doc names the document, on "ready" and "gone". Each page load is a
	// new one.
	Doc string `json:"doc"`
	// URL is the document's address, on "ready".
	URL string `json:"url"`
	// Changed marks an "evalResult" for an eval that reached a document
	// other than the one it was meant for, which did not run it.
	Changed bool `json:"changed"`
}

// onApp starts every script Go runs in a page, so it does nothing unless an
// app:// page is shown. A page cannot fake location: it is unforgeable, and
// a script cannot declare its own global named location. Without it, a
// remote page the window moved to could define window.__gogui and receive
// Go's replies and events.
const onApp = `location.protocol==="app:"&&`

// Settle returns the script that answers the page's call id: it resolves
// with result (JSON; empty means null) when errText is empty, and rejects
// with errText otherwise.
func Settle(id string, result json.RawMessage, errText string) string {
	errJS := "null"
	if errText != "" {
		errJS = jsString(errText)
	}
	return onApp + "window.__gogui&&window.__gogui.settle(" + jsString(id) + "," + errJS + "," + jsonOrNull(result) + ")"
}

// Emit returns the script that hands payload (JSON) to the page's listeners
// for name.
func Emit(name string, payload json.RawMessage) string {
	return onApp + "window.__gogui&&window.__gogui.emit(" + jsString(name) + "," + jsonOrNull(payload) + ")"
}

// Eval returns the script that runs js and posts its result back under id.
// doc is the document it is meant for, as that document's "ready" named
// it; any other document answers that the page changed instead of running
// js.
func Eval(id, js, doc string) string {
	return onApp + "window.__gogui&&window.__gogui.eval(" + jsString(id) + "," + jsString(js) + "," + jsString(doc) + ")"
}

// Guard returns the script that runs js only on an app:// page, for an Eval
// without a result in a window that has the bridge.
func Guard(js string) string {
	return onApp + "void (0,eval)(" + jsString(js) + ")"
}

// jsString quotes s as a JavaScript string literal. JSON strings are valid
// JavaScript literals; U+2028 and U+2029 are escaped by encoding/json too.
func jsString(s string) string {
	b, _ := json.Marshal(s) // a string always marshals
	return string(b)
}

// jsonOrNull returns v as a JavaScript literal: JSON is valid JavaScript.
// Anything that is not valid JSON becomes null rather than code.
func jsonOrNull(v json.RawMessage) string {
	if len(v) == 0 || !json.Valid(v) {
		return "null"
	}
	return string(v)
}
