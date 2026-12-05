package window

import (
	"bytes"
	"context"
	"log"
	"net/http"

	"github.com/go-gui-org/go-webview/internal/wire"
)

// serve answers one app:// request from the helper with the app's Handler.
// The request's context ends when the helper stops waiting for it, and when
// the window ends, so a handler that watches it does not outlive either.
func (ww *Window) serve(m wire.Msg) {
	ctx, cancel := context.WithTimeout(ww.serving, requestTimeout)
	defer cancel()
	status, mime, body := serveHTTP(ctx, ww.handler, m.URL)
	ww.send(wire.Msg{Op: wire.OpResponse, ID: m.ID, Status: status, MIME: mime, Body: body})
}

// serveHTTP runs h for a GET of url in memory: no server, no socket. A
// panic in h answers 500, as net/http's server does.
func serveHTTP(ctx context.Context, h http.Handler, url string) (status int, mime string, body []byte) {
	if h == nil {
		return http.StatusNotFound, "", nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return http.StatusBadRequest, "", nil
	}
	req.RequestURI = req.URL.RequestURI()
	rec := &recorder{header: make(http.Header)}
	defer func() {
		if p := recover(); p != nil {
			log.Printf("go-webview: panic serving %s: %v", url, p)
			status, mime, body = http.StatusInternalServerError, "", nil
		}
	}()
	h.ServeHTTP(rec, req)
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	mime = rec.header.Get("Content-Type")
	if mime == "" && rec.body.Len() > 0 {
		mime = http.DetectContentType(rec.body.Bytes())
	}
	return rec.status, mime, rec.body.Bytes()
}

// recorder is an in-memory http.ResponseWriter.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
}

func (r *recorder) Write(p []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.body.Write(p)
}
