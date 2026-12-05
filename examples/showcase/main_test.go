package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/go-gui-org/go-gui/gui"
)

func TestMainViewNoPanic(t *testing.T) {
	for _, app := range []*App{
		{},
		{Page: pagePortfolio, DarkPage: true, Inbox: []string{"Ada: hello"}},
	} {
		w := gui.NewWindow(gui.WindowCfg{State: app, Width: panelWidth, Height: panelHeight})
		_ = mainView(w).GenerateLayout(w)
	}
}

// get runs one request through the site's handler, as go-webview does
// for an app:// request.
func get(t *testing.T, urlPath string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	siteHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "app://local"+urlPath, nil))
	return rec
}

// Every file a page links to is served with 200: a missing vendor file
// would leave the page unstyled without any error in Go. A redirect fails
// too, because go-webview does not follow one: http.FileServer redirects
// index.html to the folder, so the pages link "./".
func TestPagesLinkOnlyServedFiles(t *testing.T) {
	ref := regexp.MustCompile(`(?:href|src)="([^"#:]+)"`)
	for _, page := range []string{"index.html", "portfolio.html"} {
		html, err := fs.ReadFile(pages, page)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ref.FindAllStringSubmatch(string(html), -1) {
			if rec := get(t, path.Join("/", m[1])); rec.Code != http.StatusOK {
				t.Errorf("%s links %s: status %d", page, m[1], rec.Code)
			}
		}
	}
	// The icon font, which only the icon CSS names.
	if rec := get(t, "/vendor/bootstrap-icons/fonts/bootstrap-icons.woff2"); rec.Code != http.StatusOK {
		t.Errorf("icon font: status %d", rec.Code)
	}
}

func TestCovers(t *testing.T) {
	for _, r := range repos {
		rec := get(t, "/cover/"+r.Name+".svg")
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/svg+xml" ||
			!strings.Contains(rec.Body.String(), ">"+r.Name+"<") {
			t.Errorf("%s: status %d, type %q", r.Name, rec.Code, rec.Header().Get("Content-Type"))
		}
	}
	if rec := get(t, "/cover/nope.svg"); rec.Code != http.StatusNotFound {
		t.Errorf("unknown cover: status %d, want 404", rec.Code)
	}
}

// call runs a bridge handler and returns what the page would get.
func call(t *testing.T, app *App, name string, args any) (any, error) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	var result any
	var callErr error
	newBridge(app).Call(name, raw, func(r any, e error) { result, callErr = r, e })
	return result, callErr
}

func TestBridge(t *testing.T) {
	app := &App{DarkPage: true}

	got, err := call(t, app, "page", pagePortfolio)
	if err != nil || app.Page != pagePortfolio {
		t.Fatalf("page: %v, Page %q", err, app.Page)
	}
	if m, _ := got.(map[string]string); m["theme"] != "dark" {
		t.Errorf("page answer %v, want theme dark", got)
	}
	if _, err = call(t, app, "page", "nope"); err == nil {
		t.Error("unknown page accepted")
	}

	if got, _ = call(t, app, "repos", nil); len(got.([]Repo)) != len(repos) {
		t.Errorf("repos: %v", got)
	}

	if _, err = call(t, app, "contact", map[string]string{"Name": "Ada", "Message": " "}); err == nil {
		t.Error("empty message accepted")
	}
	if _, err = call(t, app, "contact", map[string]string{"Name": "Ada", "Message": "hello"}); err != nil {
		t.Fatal(err)
	}
	if len(app.Inbox) != 1 || app.Inbox[0] != "Ada: hello" {
		t.Errorf("inbox %v", app.Inbox)
	}
	for range inboxSize + 2 {
		addInbox(app, "x")
	}
	if len(app.Inbox) != inboxSize {
		t.Errorf("inbox holds %d, want %d", len(app.Inbox), inboxSize)
	}
}

// A window with no backend has no position: the web window is then
// placed by the OS.
func TestBesideWindowWithoutPosition(t *testing.T) {
	w := gui.NewWindow(gui.WindowCfg{State: &App{}, Width: panelWidth, Height: panelHeight})
	if besideWindow(w).IsSet() {
		t.Error("position set without a backend")
	}
}
