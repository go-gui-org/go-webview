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
// string, {op, id, name, data, err}, where op is "call", "evalResult" or
// "ready".
func Bridge(post string) string {
	return strings.ReplaceAll(bridgeJS, "%POST%", post)
}

// PageMsg is one message from the page.
type PageMsg struct {
	Op   string          `json:"op"`
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Data json.RawMessage `json:"data"`
	Err  *string         `json:"err"`
}

// Settle returns the script that answers the page's call id: it resolves
// with result (JSON; empty means null) when errText is empty, and rejects
// with errText otherwise.
func Settle(id string, result json.RawMessage, errText string) string {
	errJS := "null"
	if errText != "" {
		errJS = jsString(errText)
	}
	return "window.__gogui&&window.__gogui.settle(" + jsString(id) + "," + errJS + "," + jsonOrNull(result) + ")"
}

// Emit returns the script that hands payload (JSON) to the page's listeners
// for name.
func Emit(name string, payload json.RawMessage) string {
	return "window.__gogui&&window.__gogui.emit(" + jsString(name) + "," + jsonOrNull(payload) + ")"
}

// Eval returns the script that runs js and posts its result back under id.
func Eval(id, js string) string {
	return "window.__gogui&&window.__gogui.eval(" + jsString(id) + "," + jsString(js) + ")"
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
