package main

import (
	"fmt"
	"html"
	"net/http"
	"strings"
)

// Repo is one card on the portfolio page. The page gets the list from Go
// through the bridge ("repos").
type Repo struct {
	Name     string `json:"name"`
	Category string `json:"category"`
	Summary  string `json:"summary"`
	Details  string `json:"details"`
	Hue      int    `json:"hue"`
}

const loremDetails = "Lorem ipsum dolor sit amet, consectetur adipiscing elit, sed do " +
	"eiusmod tempor incididunt ut labore et dolore magna aliqua. Ut enim ad minim " +
	"veniam, quis nostrud exercitation ullamco laboris nisi ut aliquip ex ea commodo " +
	"consequat. Duis aute irure dolor in reprehenderit in voluptate velit esse cillum " +
	"dolore eu fugiat nulla pariatur."

// repos are repositories of the go-gui-org organization. The texts are
// placeholders.
var repos = []Repo{
	{"go-gui", "core", "Lorem ipsum dolor sit amet, consectetur adipiscing elit.", loremDetails, 212},
	{"go-glyph", "core", "Sed do eiusmod tempor incididunt ut labore et dolore.", loremDetails, 262},
	{"go-webview", "companion", "Ut enim ad minim veniam, quis nostrud exercitation.", loremDetails, 190},
	{"go-video", "companion", "Duis aute irure dolor in reprehenderit in voluptate.", loremDetails, 340},
	{"go-charts", "widgets", "Excepteur sint occaecat cupidatat non proident.", loremDetails, 150},
	{"go-edit", "widgets", "Sunt in culpa qui officia deserunt mollit anim.", loremDetails, 28},
	{"go-term", "widgets", "Nemo enim ipsam voluptatem quia voluptas sit aspernatur.", loremDetails, 95},
	{"go-map", "widgets", "Neque porro quisquam est, qui dolorem ipsum quia dolor.", loremDetails, 125},
	{"go-kite", "apps", "Quis autem vel eum iure reprehenderit qui in ea voluptate.", loremDetails, 300},
	{"go-speedtest", "apps", "At vero eos et accusamus et iusto odio dignissimos.", loremDetails, 45},
}

// serveCover draws a repository's cover picture: a gradient in the
// repo's hue with its name. Generated per request, so the portfolio shows
// pictures the app made, not files.
func serveCover(w http.ResponseWriter, r *http.Request) {
	name, ok := strings.CutSuffix(r.PathValue("file"), ".svg")
	var repo *Repo
	for i := range repos {
		if ok && repos[i].Name == name {
			repo = &repos[i]
		}
	}
	if repo == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	_, _ = fmt.Fprintf(w, coverSVG, repo.Hue, (repo.Hue+50)%360, html.EscapeString(repo.Name),
		html.EscapeString(repo.Category))
}

const coverSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 360">
<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1">
<stop offset="0" stop-color="hsl(%[1]d 70%% 45%%)"/><stop offset="1" stop-color="hsl(%[2]d 75%% 30%%)"/>
</linearGradient></defs>
<rect width="640" height="360" fill="url(#g)"/>
<circle cx="560" cy="60" r="120" fill="#fff" fill-opacity=".08"/>
<circle cx="80" cy="330" r="160" fill="#fff" fill-opacity=".06"/>
<text x="40" y="200" fill="#fff" font-family="system-ui, sans-serif" font-size="64" font-weight="700">%[3]s</text>
<text x="42" y="250" fill="#fff" fill-opacity=".75" font-family="system-ui, sans-serif" font-size="28">%[4]s</text>
</svg>`
