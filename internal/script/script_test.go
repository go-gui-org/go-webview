package script

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBridgeNamesPost(t *testing.T) {
	js := Bridge("__testPost")
	if strings.Contains(js, "%POST%") || !strings.Contains(js, `window["__testPost"]`) {
		t.Fatal("post name not filled in")
	}
	// glaze on macOS defines the native function after Init scripts run, so
	// the script must look it up inside post, not once at load.
	if strings.Index(js, `window["__testPost"]`) < strings.Index(js, "const post = (m) =>") {
		t.Fatal("native post function captured at load; look it up on each post")
	}
}

func TestSettle(t *testing.T) {
	cases := []struct {
		name    string
		result  json.RawMessage
		errText string
		want    string
	}{
		{"resolve", json.RawMessage(`{"a":1}`), "", `settle("p-1",null,{"a":1})`},
		{"resolve null", nil, "", `settle("p-1",null,null)`},
		{"reject", nil, `bad "x"`, `settle("p-1","bad \"x\"",null)`},
		{"not JSON", json.RawMessage(`alert(1)`), "", `settle("p-1",null,null)`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Settle("p-1", c.result, c.errText)
			if !strings.HasSuffix(got, "window.__gogui."+c.want) {
				t.Fatalf("got %s, want suffix %s", got, c.want)
			}
		})
	}
}

func TestEvalQuotesScript(t *testing.T) {
	lineSep := string(rune(0x2028))
	got := Eval("e1", "document.title + '</script>'"+lineSep)
	if !strings.HasPrefix(got, `window.__gogui&&window.__gogui.eval("e1","document.title + '`) {
		t.Fatalf("got %s", got)
	}
	// The script travels as a string literal: no raw tag or line separator.
	if strings.Contains(got, "</script>") || strings.Contains(got, lineSep) {
		t.Fatalf("not escaped: %s", got)
	}
	esc := func(hex string) string { return string(rune(0x5c)) + "u" + hex }
	if !strings.Contains(got, esc("003c")+"/script"+esc("003e")) || !strings.Contains(got, esc("2028")) {
		t.Fatalf("escapes missing: %s", got)
	}
}

func TestEmit(t *testing.T) {
	got := Emit("tick", json.RawMessage(`3`))
	if !strings.HasSuffix(got, `window.__gogui.emit("tick",3)`) {
		t.Fatalf("got %s", got)
	}
}
