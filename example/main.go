// Demo of layout-ui: go run ./example, then open http://127.0.0.1:8159
package main

import (
	_ "embed"
	"html/template"
	"log"
	"net/http"

	layoutui "github.com/SORNISITH/layout-ui"
	themeui "github.com/SORNISITH/theme-ui"
	"github.com/gin-gonic/gin"
)

//go:embed index.html
var pageText string

var page = template.Must(template.New("page").Parse(pageText))

// check [Private]: stops the demo on a setup error.
func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

// sendPage [Private]: sends one small demo UI inside the grid.
func sendPage(c *gin.Context, title, body string) {
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>`+title+`</title>
<style>
body{margin:0;padding:1rem;font:16px/1.5 var(--nz-font,system-ui,sans-serif);background:var(--nz-panel,#fff);color:var(--nz-text,#222)}
h1{margin:0 0 .5rem;font-size:1.25rem}p{margin:0;color:var(--nz-muted,#636363)}
</style></head><body>`+body+`</body></html>`))
}

func main() {
	r := gin.New()
	check(themeui.New(themeui.Config{Router: r, Pick: func(c *gin.Context) themeui.Theme {
		name, _ := c.Cookie("theme")
		theme, _ := themeui.Find(name)
		return theme
	}}).Init())

	layout := layoutui.New(layoutui.Config{Router: r, Pages: map[string]layoutui.Page{
		"/demo": {Title: "Layout demo", Items: []layoutui.Item{
			{UI: layoutui.Self, Col: 1, Row: 1, Width: 8, Rows: 2},
			{UI: "/demo/billing", Col: 9, Row: 1, Width: 4},
			{UI: "/demo/notes", Col: 9, Row: 2, Width: 4},
		}},
		"/demo/account": {Title: "Account grid", Items: []layoutui.Item{
			{UI: "/demo/billing", Width: 6},
			{UI: "/demo/notes", Width: 6},
		}},
	}})
	check(layout.Init())

	r.GET("/demo", func(c *gin.Context) {
		sendPage(c, "My profile", `<h1>My profile</h1><p>This UI lives on /demo and becomes a card inside its own grid.</p>`)
	})
	r.GET("/demo/billing", func(c *gin.Context) {
		sendPage(c, "Billing", `<h1>Billing</h1><p>Plan: Tea Club, $5 a month.</p>`)
	})
	r.GET("/demo/notes", func(c *gin.Context) {
		sendPage(c, "Notes", `<h1>Notes</h1><p>Remember to water the plants.</p>`)
	})

	r.GET("/", func(c *gin.Context) {
		if name, set := c.GetQuery("theme"); set {
			if theme, ok := themeui.Find(name); ok {
				c.SetCookie("theme", theme.Name, 0, "/", "", false, true)
			} else {
				c.SetCookie("theme", "", -1, "/", "", false, true)
			}
			c.Redirect(http.StatusSeeOther, "/")
			return
		}
		name, _ := c.Cookie("theme")
		theme, _ := themeui.Find(name)
		c.Header("Content-Type", "text/html; charset=utf-8")
		if err := page.Execute(c.Writer, gin.H{"Themes": themeui.Themes, "Theme": theme}); err != nil {
			log.Print(err)
		}
	})

	check(r.Run("127.0.0.1:8159"))
}
