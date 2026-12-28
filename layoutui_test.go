package layoutui

import (
	"net/http"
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
	for _, want := range []string{"data-own", `--col:1/span 8;--row:1/span 2`, `--col:9/span 4;--row:1/span 1;--height:36rem`, `data-ui="/comments?topic=a&amp;stars=1"`, "--rows:min-content 1fr;", `"theme":":root{--nz-round:7px}"`, `src="/layout-ui/cards.js"`, "&lt;b&gt;"} {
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
	if _, page := get("/home"); strings.Contains(page, "watch.js") {
		t.Error("hot reload without Watch")
	}
	m.Watch("/dev/version")
	before := m.Version()
	hand(`{"themeCSS":":root{--nz-bg:red}","pages":{"/new":{"items":[{"ui":"/a"}]}}}`)
	if code, page := get("/new"); code != 200 || !strings.Contains(page, `data-address="/dev/version"`) || m.ThemeCSS() != ":root{--nz-bg:red}" || m.Version() == before {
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

func TestCardHidesTheBar(t *testing.T) {
	if !strings.Contains(CardCSS, "::part(navigation)") {
		t.Error("a card shows the bar of its page, it is in a shadow root")
	}
}

func TestParts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	m := New(Config{Router: r, Parts: map[string][]Part{
		AllPages:   {{Part: "navigation", Side: "left", Width: 2}, {Part: Content}, {Part: "footer", Hide: true}, {Part: "nav-cart", In: "navigation"}, {Part: "nav-logo", In: "navigation", Push: true}},
		"/p/:slug": {{Part: "reviews", In: Content, Width: 6}, {Part: "product", In: Content, Width: 6}, {UI: "/auctions?a=1&b", In: Content, Title: "<b>"}},
	}})
	if err := m.Init(); err != nil {
		t.Fatal(err)
	}
	const html = `<html><head></head><body><header part="navigation"></header><main><i>1</i></main></body></html>`
	page := func(c *gin.Context) {
		c.Header("Content-Length", strconv.Itoa(len(html)))
		c.Data(200, "text/html; charset=utf-8", []byte(html))
	}
	r.GET("/", page)
	r.GET("/p/:slug", page)
	r.GET("/data", func(c *gin.Context) { c.JSON(200, gin.H{"html": "</head>"}) })
	r.GET("/stream", func(c *gin.Context) {
		c.Header("Content-Type", "text/html")
		c.Status(201)
		c.Writer.WriteHeaderNow()
		for _, half := range []string{"<head></he", "ad>"} {
			_, _ = c.Writer.WriteString(half)
			c.Writer.Flush()
		}
	})
	r.GET("/empty", func(c *gin.Context) { c.Status(204) })
	get := func(path string, code int) string {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if length := w.Header().Get("Content-Length"); w.Code != code || length != "" && length != strconv.Itoa(w.Body.Len()) {
			t.Error(path, w.Code, length, w.Body.Len())
		}
		return w.Body.String()
	}
	home, product := get("/", 200), get("/p/shoe", 200)
	for _, want := range []string{`<style id="nz-parts">`, "grid-column:1/3;grid-row:1/span 50", "[part~=footer],::part(footer){display:none!important}", "[part~=nav-logo],::part(nav-logo){order:2;margin-inline-start:auto}", "::part(navigation-group){display:contents}"} {
		if !strings.Contains(home, want) || !strings.Contains(product, want) {
			t.Error("missing ", want)
		}
	}
	if strings.Contains(home, "iframe") || strings.Contains(home, "reviews") {
		t.Error("the parts of another page: ", home)
	}
	for _, want := range []string{"[part~=product],::part(product){order:2}", "grid-column:span 6", `<iframe title="&lt;b&gt;" data-ui="/auctions?a=1&amp;b"`, `"></iframe></main>`, `id="nz-cards">{"`, `src="/layout-ui/cards.js"`} {
		if !strings.Contains(product, want) {
			t.Error("missing ", want)
		}
	}
	if !strings.Contains(get("/layout-ui/cards.js", 200), "new ResizeObserver") || !strings.Contains(get("/layout-ui/watch.js", 200), "location.reload") {
		t.Error("the scripts are not there")
	}
	if !strings.Contains(get("/stream", 201), `</style></head>`) {
		t.Error("a page in two halves has no parts")
	}
	if get("/p/shoe?nz-card=1", 200) != html || get("/data", 200) != `{"html":"\u003c/head\u003e"}` || get("/empty", 204) != "" {
		t.Error("an answer without parts changed")
	}
	for name, parts := range map[string][]Part{
		"css": {{Part: "a}b"}}, "twice": {{Part: "a"}, {Part: "a"}}, "both": {{Part: "a", UI: "/b"}}, "none": {{}}, "wide": {{Part: "a", Width: 13}}, "wide phone": {{Part: "a", In: Content, Phone: 13}}, "tablet": {{Part: "a", In: Content, Tablet: -1}}, "side": {{Part: "a", Side: "top"}},
		"two left": {{Part: "a", Side: "left"}, {Part: "b", Side: "left"}}, "no space": {{Part: "a", Side: "left", Width: 6}, {Part: "b", Side: "right", Width: 6}}, "other site": {{UI: "//evil.example.com", In: Content}}, "card in bar": {{UI: "/b", In: "navigation"}}, "area": {{Part: "a", In: "x y"}},
		"height": {{UI: "/b", In: Content, Height: "1px;}"}}, "side in bar": {{Part: "a", In: "navigation", Side: "left"}},
	} {
		if _, _, err := m.Preview("/", map[string][]Part{"/": parts}); err == nil {
			t.Error("accepted: ", name)
		}
	}
	if _, _, err := m.Preview("/", map[string][]Part{"home": nil}); err == nil {
		t.Error("accepted an address without /")
	}
	r.GET("/panic", func(*gin.Context) { panic("x") })
	func() {
		defer func() { _ = recover() }()
		get("/panic", 200)
	}()
}

func TestPartsSavedCopy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if err := New(Config{Router: r, Parts: map[string][]Part{AllPages: {{Part: "footer", Hide: true}}}}).Init(); err != nil {
		t.Fatal(err)
	}
	r.GET("/", func(c *gin.Context) {
		if c.GetHeader("If-None-Match") != "" {
			c.Status(http.StatusNotModified)
			return
		}
		c.Data(200, "text/html", []byte("<head></head>"))
	})
	for accept, want := range map[string]int{"text/html,*/*": 200, "image/png": 304} {
		q := httptest.NewRequest("GET", "/", nil)
		q.Header.Set("Accept", accept)
		q.Header.Set("If-None-Match", `"old"`)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, q)
		if w.Code != want {
			t.Errorf("%s: %d, want %d", accept, w.Code, want)
		}
	}
}

func TestSmallScreens(t *testing.T) {
	m := New(Config{})
	css := func(part Part) string {
		t.Helper()
		part.Part, part.In = "a", Content
		text, _, err := m.Preview("/x", map[string][]Part{"/x": {part, {Part: "b", In: Content}}})
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	if text := css(Part{Width: 6}); strings.Contains(text, tabletScreen) || strings.Contains(text, phoneScreen) {
		t.Error("small screens changed without Tablet and Phone", text)
	}
	text := css(Part{Phone: 6, Height: "20rem"})
	_, phone, _ := strings.Cut(text, phoneScreen)
	if strings.Contains(text, tabletScreen) || !strings.Contains(phone, "::part(a){grid-column:span 6}") || !strings.Contains(phone, "::part(b){grid-column:span 12}") || !strings.Contains(text, "min-height:20rem") {
		t.Error(text)
	}
}
