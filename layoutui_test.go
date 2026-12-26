package layoutui

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestPages(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if err := New(Config{Router: r, CSS: ":root{--nz-round:7px}", Pages: map[string]Page{
		"/profile": {Items: []Item{{UI: Self, Col: 1, Width: 8, Rows: 2, Row: 1}, {UI: "/billing", Col: 9, Row: 1, Title: "<b>", Height: "36rem"}, {UI: "/comments?topic=a&stars=1", Col: 9, Row: 2}}},
		"/account": {Title: "Account", Columns: 2, Items: []Item{{UI: "/profile"}, {UI: "/billing", Width: 1}}},
	}}).Init(); err != nil {
		t.Fatal(err)
	}
	r.GET("/profile", func(c *gin.Context) { c.String(200, "the profile") })
	r.POST("/profile", func(c *gin.Context) { c.String(200, "posted") })
	get := func(method, path string) string {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		if w.Code != 200 {
			t.Error(path, w.Code)
		}
		return w.Body.String()
	}
	page := get("GET", "/profile")
	for _, want := range []string{"data-own", `--col:1/span 8;--row:1/span 2`, `--col:9/span 4;--row:1/span 1;--height:36rem`, `data-ui="/comments?topic=a&amp;stars=1"`, "--rows:min-content 1fr;", `theme = ":root{--nz-round:7px}"`, "&lt;b&gt;"} {
		if !strings.Contains(page, want) {
			t.Error("missing ", want)
		}
	}
	if get("GET", "/profile?nz-card=1") != "the profile" || get("POST", "/profile") != "posted" {
		t.Error("the UI itself is not reached")
	}
	if page := get("GET", "/account"); !strings.Contains(page, "<title>Account") || !strings.Contains(page, "--col:auto/span 2") {
		t.Error(page)
	}
}

func TestWrong(t *testing.T) {
	for name, page := range map[string]Page{
		"empty":     {},
		"too wide":  {Items: []Item{{UI: "/a", Col: 9, Width: 5}}},
		"other app": {Items: []Item{{UI: "https://example.com"}}},
		"no scheme": {Items: []Item{{UI: "//example.com"}}},
		"backslash": {Items: []Item{{UI: `/\example.com`}}},
		"script":    {Items: []Item{{UI: "javascript:alert(1)"}}},
		"two self":  {Items: []Item{{UI: Self}, {UI: Self}}},
		"itself":    {Items: []Item{{UI: "/x"}}},
		"height":    {Items: []Item{{UI: "/a", Height: "1px;color:red"}}},
		"gap":       {Gap: "}", Items: []Item{{UI: "/a"}}},
	} {
		if New(Config{Router: gin.New(), Pages: map[string]Page{"/x": page}}).Init() == nil {
			t.Error("accepted: ", name)
		}
	}
	if New(Config{Router: gin.New(), Pages: map[string]Page{"/x": {Items: []Item{{UI: "/y"}}}, "/y": {Items: []Item{{UI: "/x"}}}}}).Init() == nil {
		t.Error("accepted a circle")
	}
	if New(Config{}).Init() == nil {
		t.Error("accepted no router")
	}
}

func TestFile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	file := filepath.Join(t.TempDir(), "layout.config")
	start := func() (*Module, func(path string) (int, string), error) {
		r := gin.New()
		m := New(Config{Router: r, File: file, Pages: map[string]Page{"/code": {Title: "Code", Items: []Item{{UI: "/a"}}}}})
		err := m.Init()
		r.GET("/a", func(c *gin.Context) { c.String(200, "ui a") })
		return m, func(path string) (int, string) {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			if size := w.Header().Get("Content-Length"); size != "" && size != strconv.Itoa(w.Body.Len()) {
				t.Errorf("%s: the browser gets only %s of %d bytes", path, size, w.Body.Len())
			}
			return w.Code, w.Body.String()
		}, err
	}
	m, get, err := start()
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := get("/home"); code != 404 {
		t.Error("/home = ", code)
	}
	layout := Layout{CSS: ":root{--nz-gap:3px}", Theme: map[string]string{"name": "nord"}, Pages: map[string]Page{
		"/home": {RowHeight: "12px", Items: []Item{{UI: "/b?x=1&y=2", Col: 1, Row: 300, Width: 6, Rows: 200}}},
		"/a":    {Items: []Item{{UI: Self, Width: 8}, {UI: "/b", Width: 4}}},
		"/code": {Title: "File", Items: []Item{{UI: "/b"}}},
	}}
	first, err := m.Save(layout)
	if err != nil {
		t.Fatal(err)
	}
	check := func(get func(string) (int, string)) {
		t.Helper()
		for path, want := range map[string]string{"/home": `class="even" style="--columns:12;--rows:none;--row-height:12px;`, "/a": "data-own", "/a?nz-card=1": "ui a", "/code": "<title>File"} {
			if code, page := get(path); code != 200 || !strings.Contains(page, want) {
				t.Errorf("%s = %d %s", path, code, page)
			}
		}
	}
	check(get)
	if _, err := m.Save(layout); err != ErrChanged {
		t.Error("an old layout replaced a new one: ", err)
	}
	again, get2, err := start() // like after a restart
	if err != nil {
		t.Fatal(err)
	}
	check(get2)
	read, err := again.Layout()
	if err != nil || read.Version != first || read.Theme["name"] != "nord" {
		t.Error(read, err)
	}
	for _, wrong := range []Layout{{CSS: "</style>"}, {Pages: map[string]Page{"/x": {}}}, {Pages: map[string]Page{"/x": {RowHeight: "1px;}", Items: []Item{{UI: "/a"}}}}}} {
		wrong.Version = first
		if _, err := m.Save(wrong); err == nil {
			t.Error("saved: ", wrong)
		}
	}
	check(get)
	if content, _ := os.ReadFile(file); version(content) != first || strings.Contains(string(content), "version") {
		t.Error("the file changed: ", string(content))
	}
	hand := func(content string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		m.looked.Store(0)
	}
	if _, page := get("/home"); strings.Contains(page, "setInterval") {
		t.Error("hot reload without Watch")
	}
	m.Watch("/dev/version")
	before := m.Version()
	hand(`{"themeCSS":":root{--nz-bg:red}","pages":{"/new":{"items":[{"ui":"/a"}]}}}`)
	if code, page := get("/new"); code != 200 || !strings.Contains(page, `fetch("/dev/version")`) || m.ThemeCSS() != ":root{--nz-bg:red}" || m.Version() == before {
		t.Error("the file is not read again: ", code, m.ThemeCSS())
	}
	if code, _ := get("/home"); code != 404 {
		t.Error("the old page is still there: ", code)
	}
	hand(`{"pagez":{}}`)
	if code, _ := get("/new"); code != 200 {
		t.Error("a wrong file removed the page: ", code)
	}
	if _, _, err := start(); err == nil {
		t.Error("accepted a wrong file")
	}
}

func TestWholePage(t *testing.T) {
	m := New(Config{})
	for width, wide := range map[int]bool{0: true, 12: true, 8: false} {
		html, own, err := m.render("/", Page{Items: []Item{{UI: Self, Width: width}}}, nil, "")
		if err != nil || !own || strings.Contains(string(html), `class="wide" data-own`) != wide {
			t.Error(width, own, err)
		}
	}
}
