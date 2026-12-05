package webview_test

import (
	"os"
	"strings"
	"testing"
)

// snippets pins Go quoted in the docs to the source it comes from: each
// guide must contain the marked region byte for byte, so the docs cannot
// drift from code that compiles.
var snippets = []struct {
	source, marker string
	guides         []string
}{
	{"examples/hello/main.go", "open", []string{"README.md"}},
	{"examples/showcase/main.go", "beside", []string{"README.md"}},
}

func TestDocSnippets(t *testing.T) {
	for _, s := range snippets {
		region := snippetRegion(t, s.source, s.marker)
		for _, guide := range s.guides {
			doc, err := os.ReadFile(guide)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.ReplaceAll(string(doc), "\r\n", "\n"), region) {
				t.Errorf("%s does not quote snippet %q from %s as it is now", guide, s.marker, s.source)
			}
		}
	}
}

// snippetRegion returns the lines between the doc:snippet markers.
func snippetRegion(t *testing.T, path, marker string) string {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(src), "\r\n", "\n")
	begin := "// doc:snippet-begin " + marker + "\n"
	end := "// doc:snippet-end " + marker + "\n"
	i := strings.Index(text, begin)
	j := strings.Index(text, end)
	if i < 0 || j < i {
		t.Fatalf("%s: no snippet %q", path, marker)
	}
	return strings.TrimRight(text[i+len(begin):j], "\n") + "\n"
}
