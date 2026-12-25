package layoutui

import (
	"net/http/httptest"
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
