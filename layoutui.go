// Package layoutui:
//
//	err := layoutui.New(layoutui.Config{Router: r, Pages: map[string]layoutui.Page{
//		"/profile": {Items: []layoutui.Item{{UI: layoutui.Self, Width: 8}, {UI: "/billing", Width: 4}}},
//	}}).Init() // before the UI modules
//
// Routes: the pages without their own UI, GET /account
// Custom: Config{Theme: "dark", CSS: ":root{--bg:#fff}"}
package layoutui

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
)

//go:embed web/page.html
var pageHTML string

var (
	pageTemplate = template.Must(template.New("page").Parse(pageHTML))
	length       = regexp.MustCompile(`^\d+(\.\d+)?(px|rem|em|ch|%|vh|dvh|svh)$`)
)

// Self [Public]: the UI that lives on the address of the page.
const Self = "self"

// cardQuery [Private]: marks the address of a UI that is shown as a card.
const cardQuery = "nz-card"

// Item [Public]: one UI on the grid; without Col and Row it takes the next free place.
type Item struct {
	UI     string // Self | "/billing" | "/comments?topic=post:hello", an address of this app
	Col    int    // 1 = first column
	Row    int    // 1 = first row
	Width  int    // columns, all (default)
	Rows   int    // rows, 1 (default)
	Height string // "" (default): as high as the UI, at most the window | "full": no limit | "36rem"
	Title  string // for screen readers, the address (default)
	CSS    string // ".toolbar{display:none}", for this card only
}

// Page [Public]: the grid of one page.
type Page struct {
	Title    string // title of Self (default)
	Columns  int    // 12 (default)
	Gap      string // "12px" (default) or the gap of the theme
	MaxWidth string // "90rem" (default)
	Items    []Item // small screens show them in this order
}

// Config [Public]: settings.
type Config struct {
	Router gin.IRouter     // required, the main router
	Pages  map[string]Page // {"/profile": {...}}, address -> grid
	Theme  string          // "auto" (default) | "light" | "dark"
	Lang   string          // "en" (default)
	CSS    string          // ":root{--nz-round:.6rem}", for the page and all cards
}

// Module [Public]: places UIs on pages.
type Module struct{ config Config }

// New [Public]: creates the module.
func New(config Config) *Module {
	if config.Theme == "" {
		config.Theme = "auto"
	}
	if config.Lang == "" {
		config.Lang = "en"
	}
	return &Module{config}
}

// card [Private]: one item for the template.
type card struct {
	Src, Title, Height, CSS string
	Own                     bool
	Style                   template.CSS
}

// Init [Public]: checks the grids and mounts the pages; call it before Init of the UI modules.
func (m *Module) Init() error {
	c := m.config
	if c.Router == nil || len(c.Pages) == 0 {
		return errors.New("layout-ui: Router and Pages are required")
	}
	if c.Theme != "auto" && c.Theme != "light" && c.Theme != "dark" {
		return fmt.Errorf("layout-ui: unknown Theme %q", c.Theme)
	}
	parents, alone := map[string][]byte{}, map[string][]byte{}
	for path, page := range c.Pages {
		html, own, err := m.render(path, page)
		if err != nil {
			return fmt.Errorf("layout-ui: page %s: %w", path, err)
		}
		if own {
			parents[path] = html
		} else {
			alone[path] = html
		}
	}
	c.Router.Use(func(g *gin.Context) {
		html, ok := parents[g.Request.URL.Path]
		if ok && g.Request.Method == http.MethodGet && !g.Request.URL.Query().Has(cardQuery) {
			send(g, html)
			g.Abort()
		}
	})
	for path, html := range alone {
		c.Router.GET(path, func(g *gin.Context) { send(g, html) })
	}
	return nil
}

// render [Private]: checks one page and returns its HTML; own reports if it has its own UI.
func (m *Module) render(path string, page Page) (html []byte, own bool, err error) {
	or := func(value *string, fallback string) {
		if *value == "" {
			*value = fallback
		}
	}
	if page.Gap != "" && !length.MatchString(page.Gap) {
		return nil, false, errors.New("Gap is like 12px")
	}
	or(&page.Gap, "var(--nz-gap,12px)")
	or(&page.MaxWidth, "90rem")
	if page.Columns == 0 {
		page.Columns = 12
	}
	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, ":*?#") {
		return nil, false, errors.New("the address is like /profile")
	}
	if page.Columns < 1 || page.Columns > 24 || len(page.Items) == 0 || !length.MatchString(page.MaxWidth) {
		return nil, false, errors.New("needs Items, 1 to 24 Columns, and MaxWidth like 90rem")
	}
	rows, ends := 1, map[int]bool{}
	cards := make([]card, len(page.Items))
	for i, item := range page.Items {
		if item.Width == 0 {
			item.Width = page.Columns - max(item.Col-1, 0)
		}
		if item.Rows == 0 {
			item.Rows = 1
		}
		if item.Col < 0 || item.Row < 0 || item.Rows < 1 || item.Rows > 50 || item.Row > 100 || item.Width < 1 || max(item.Col, 1)-1+item.Width > page.Columns {
			return nil, false, fmt.Errorf("item %d (%s) does not fit in %d columns", i+1, item.UI, page.Columns)
		}
		if item.Height != "" && item.Height != "full" && !length.MatchString(item.Height) {
			return nil, false, fmt.Errorf("item %d: Height is \"full\" or like 36rem", i+1)
		}
		or(&item.Title, item.UI)
		cards[i] = card{Src: item.UI, Title: item.Title, Height: item.Height, CSS: item.CSS}
		if item.UI == Self {
			if own {
				return nil, false, errors.New("Self is there two times")
			}
			own, cards[i].Own = true, true
		} else if err := m.checkUI(path, item.UI); err != nil {
			return nil, false, fmt.Errorf("item %d: %w", i+1, err)
		}
		place := func(at, size int) string {
			if at == 0 {
				return fmt.Sprintf("auto/span %d", size)
			}
			return fmt.Sprintf("%d/span %d", at, size)
		}
		if item.Row > 0 {
			rows = max(rows, item.Row+item.Rows-1)
			if item.Rows > 1 {
				ends[item.Row+item.Rows-1] = true
			}
		}
		style := "--col:" + place(item.Col, item.Width) + ";--row:" + place(item.Row, item.Rows)
		if length.MatchString(item.Height) {
			style += ";--height:" + item.Height
		}
		cards[i].Style = template.CSS(style)
	}
	// A high card stretches only its last row, so the cards beside it stay together.
	tracks := slices.Repeat([]string{"min-content"}, rows)
	if len(ends) == 1 { // shortcut: with more high cards all rows share the space
		for row := range ends {
			tracks[row-1] = "1fr"
		}
	}
	var out bytes.Buffer
	err = pageTemplate.Execute(&out, map[string]any{"Page": page, "Cards": cards, "Config": m.config, "CSS": template.CSS(m.config.CSS), "Query": cardQuery,
		"Grid": template.CSS(fmt.Sprintf("--columns:%d;--rows:%s;--gap:%s;--max:%s", page.Columns, strings.Join(tracks, " "), page.Gap, page.MaxWidth))})
	return out.Bytes(), own, err
}

// checkUI [Private]: allows only addresses of this app, and no page inside itself.
func (m *Module) checkUI(path, ui string) error {
	link, err := url.Parse(ui)
	if err != nil || link.Scheme != "" || link.Host != "" || !strings.HasPrefix(ui, "/") || strings.HasPrefix(ui, "//") || strings.Contains(ui, `\`) {
		return fmt.Errorf("UI is Self or an address of this app like /billing, not %q", ui)
	}
	other, isPage := m.config.Pages[link.Path]
	for _, item := range other.Items {
		if item.UI == Self {
			isPage = false
		}
	}
	if link.Path == path || isPage {
		return fmt.Errorf("%s is a grid, it cannot be a card; use Self for the UI of this page", ui)
	}
	return nil
}

// send [Private]: sends a page.
func send(g *gin.Context, html []byte) {
	g.Header("Cache-Control", "no-cache")
	g.Data(http.StatusOK, "text/html; charset=utf-8", html)
}
