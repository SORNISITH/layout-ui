// Package layoutui:
//
//	err := layoutui.New(layoutui.Config{Router: r, Pages: map[string]layoutui.Page{
//		"/profile": {Items: []layoutui.Item{{UI: layoutui.Self, Width: 8}, {UI: "/billing", Width: 4}}},
//	}}).Init() // before the UI modules
//
// Saved layout: Config{File: "layout.config"}, made with layout-module-app or by hand
// Routes: the pages without their own UI, GET /account
// Components: Config{Parts: map[string][]layoutui.Part{"*": {{Part: "navigation", Side: "left", Width: 2}, {Part: "content"}}}}
// Custom: Config{Theme: "dark", CSS: ":root{--bg:#fff}"}
package layoutui

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"html/template"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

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

// CardCSS [Public]: changes a UI that is shown as a card, for an editor.
const CardCSS = `html[data-card],html[data-card] body{background:transparent!important;min-height:0!important;scrollbar-gutter:auto!important}html[data-card] .page{max-width:none;margin:0;padding:1px}html[data-card]:not([data-own]){--scale:1!important}html[data-card]:not([data-own]) :is([part~=navigation],[part~=footer]),html[data-card]:not([data-own]) ::part(navigation){display:none!important}html[data-card] :is(main,.page)>:nth-last-child(1 of :not([hidden],script,dialog)){margin-bottom:0}`

// Item [Public]: one UI on the grid; without Col and Row it takes the next free place.
type Item struct {
	UI     string `json:"ui"`               // Self | "/billing" | "/comments?topic=post:hello", an address of this app
	Col    int    `json:"col,omitempty"`    // 1 = first column
	Row    int    `json:"row,omitempty"`    // 1 = first row
	Width  int    `json:"width,omitempty"`  // columns, all (default)
	Rows   int    `json:"rows,omitempty"`   // rows, 1 (default)
	Height string `json:"height,omitempty"` // "" (default): as high as the UI, at most the window | "full": no limit, with RowHeight cards below move down | "36rem"
	Title  string `json:"title,omitempty"`  // for screen readers, the address (default)
	CSS    string `json:"css,omitempty"`    // ".toolbar{display:none}", for this card only
}

// Page [Public]: the grid of one page.
type Page struct {
	Title     string `json:"title,omitempty"`     // title of Self (default)
	Columns   int    `json:"columns,omitempty"`   // 12 (default)
	Gap       string `json:"gap,omitempty"`       // "12px" (default) or the gap of the theme
	MaxWidth  string `json:"maxWidth,omitempty"`  // "90rem" (default)
	RowHeight string `json:"rowHeight,omitempty"` // "" (default): rows as high as the UIs | "12px": all rows the same, a card scrolls inside
	Items     []Item `json:"items"`               // small screens show them in this order
}

// Layout [Public]: the content of Config.File.
type Layout struct {
	Theme    map[string]string `json:"theme,omitempty"`    // choices of the editor, not used by the pages
	ThemeCSS string            `json:"themeCSS,omitempty"` // made from Theme by the editor
	CSS      string            `json:"css,omitempty"`      // your own, for the page and all cards, after Config.CSS
	Parts    map[string][]Part `json:"parts,omitempty"`    // order of the components, address or "*" -> parts
	Pages    map[string]Page   `json:"pages"`              // stronger than Config.Pages on the same address
	Version  string            `json:"version,omitempty"`  // which file was read, not saved
}

// ErrChanged [Public]: the file is not the one that was read.
var ErrChanged = errors.New("layout-ui: the file changed since it was opened, reload it first")

// Config [Public]: settings.
type Config struct {
	Router gin.IRouter       // required, the main router
	Pages  map[string]Page   // {"/profile": {...}}, address -> grid
	Parts  map[string][]Part // {"*": {{Part: "navigation", Side: "left", Width: 2}, {Part: "content"}}}
	File   string            // "layout.config", a saved Layout; no file yet is fine
	Theme  string            // "auto" (default) | "light" | "dark"
	Lang   string            // "en" (default)
	CSS    string            // ":root{--nz-round:.6rem}", for the page and all cards
}

// Module [Public]: places UIs on pages.
type Module struct {
	config Config
	mu     sync.Mutex
	stamp  string       // which file is shown, under mu
	looked atomic.Int64 // when the file was checked
	state  atomic.Pointer[state]
	watch  string // address that answers Version, "" = no hot reload
}

// state [Private]: everything that is shown now.
type state struct {
	pages    map[string]shown
	parts    map[string]placed
	themeCSS string
}

// shown [Private]: one finished page; own reports if the address has its own UI.
type shown struct {
	html []byte
	own  bool
}

// New [Public]: creates the module.
func New(config Config) *Module {
	if config.Theme == "" {
		config.Theme = "auto"
	}
	if config.Lang == "" {
		config.Lang = "en"
	}
	return &Module{config: config}
}

// card [Private]: one item for the template.
type card struct {
	Src, Title, Height, CSS string
	Own, Wide               bool
	Style                   template.CSS
}

// Init [Public]: checks the grids and mounts the pages; call it before Init of the UI modules.
func (m *Module) Init() error {
	c := m.config
	if c.Router == nil || len(c.Pages) == 0 && len(c.Parts) == 0 && c.File == "" {
		return errors.New("layout-ui: Router, and Pages, Parts or File are required")
	}
	if c.Theme != "auto" && c.Theme != "light" && c.Theme != "dark" {
		return fmt.Errorf("layout-ui: unknown Theme %q", c.Theme)
	}
	if err := m.load(); err != nil {
		return err
	}
	c.Router.Use(func(g *gin.Context) {
		m.reload()
		now := m.state.Load()
		page, ok := now.pages[g.Request.URL.Path]
		if ok && g.Request.Method == http.MethodGet && !(page.own && g.Request.URL.Query().Has(cardQuery)) {
			page := page.html
			if m.watch != "" {
				page = append(slices.Clip(page), m.hotReload()...)
			}
			send(g, page)
			g.Abort()
			return
		}
		if one, ok := now.partsOf(g); ok && g.Request.Method == http.MethodGet && !g.Request.URL.Query().Has(cardQuery) {
			m.serveParts(g, one)
		}
	})
	for path, script := range map[string][]byte{cardsPath: cardsJS, watchPath: watchJS} {
		c.Router.GET(path, func(g *gin.Context) {
			g.Header("Cache-Control", "no-cache")
			g.Header("X-Content-Type-Options", "nosniff")
			g.Data(http.StatusOK, "text/javascript; charset=utf-8", script)
		})
	}
	for path := range c.Pages {
		if !m.state.Load().pages[path].own {
			c.Router.GET(path, func(g *gin.Context) { g.Status(http.StatusNotFound) }) // answered above
		}
	}
	return nil
}

// Pages [Public]: returns the pages of Config, for an editor.
func (m *Module) Pages() map[string]Page { return maps.Clone(m.config.Pages) }

// CSS [Public]: returns Config.CSS, for an editor.
func (m *Module) CSS() string { return m.config.CSS }

// ThemeCSS [Public]: returns the saved theme, for themeui.Config{CSS: layout.ThemeCSS}.
func (m *Module) ThemeCSS() string {
	if now := m.state.Load(); now != nil {
		return now.themeCSS
	}
	return ""
}

// started [Private]: another value after a restart of the app.
var started = time.Now().UnixNano()

// Addresses of the scripts.
const (
	cardsPath = "/layout-ui/cards.js"
	watchPath = "/layout-ui/watch.js"
)

// hotReload [Private]: reloads the page when the version is another one.
func (m *Module) hotReload() string {
	return `<script src="` + watchPath + `" data-address="` + html.EscapeString(m.watch) + `" data-version="` + html.EscapeString(m.Version()) + `"></script>`
}

// cardData [Private]: the values for cards.js.
func cardData(theme, title string) map[string]string {
	return map[string]string{"mark": cardQuery, "title": title, "theme": theme, "css": CardCSS}
}

// Watch [Public]: open pages reload when the file or the app changes; address answers Version. Only while you develop, before the app starts.
func (m *Module) Watch(address string) { m.watch = address }

// Version [Public]: changes with the file and with every start of the app.
func (m *Module) Version() string {
	m.reload()
	m.mu.Lock()
	defer m.mu.Unlock()
	return fmt.Sprint(started, " ", m.stamp)
}

// load [Private]: reads the file and shows it.
func (m *Module) load() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	stamp := m.fileStamp()
	if m.state.Load() != nil && stamp == m.stamp {
		return nil
	}
	m.stamp = stamp
	layout, err := m.Layout()
	if err != nil {
		return err
	}
	return m.show(layout)
}

// reload [Private]: shows a file that was changed by hand, looks at most 4 times a second.
func (m *Module) reload() {
	now, last := time.Now().UnixNano(), m.looked.Load()
	if m.config.File == "" || now-last < int64(time.Second/4) || !m.looked.CompareAndSwap(last, now) {
		return
	}
	if err := m.load(); err != nil {
		slog.Error("layout-ui: the old layout stays", "error", err)
	}
}

// fileStamp [Private]: changes with the file, "" without a file.
func (m *Module) fileStamp() string {
	info, err := os.Stat(m.config.File)
	if err != nil {
		return ""
	}
	return fmt.Sprint(info.ModTime().UnixNano(), " ", info.Size())
}

// Layout [Public]: reads Config.File; empty without a file.
func (m *Module) Layout() (Layout, error) {
	var layout Layout
	content, err := m.read()
	if err != nil || content == nil {
		return layout, err
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&layout); err != nil {
		return layout, fmt.Errorf("layout-ui: %s: %w", m.config.File, err)
	}
	layout.Version = version(content)
	return layout, nil
}

// Save [Public]: checks the layout, writes Config.File and shows it at once; the new version is returned.
func (m *Module) Save(layout Layout) (string, error) {
	if m.config.File == "" {
		return "", errors.New("layout-ui: File is required to save")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	old, err := m.read()
	if err != nil {
		return "", err
	}
	if version(old) != layout.Version {
		return "", ErrChanged
	}
	before := m.state.Load()
	if err := m.show(layout); err != nil {
		return "", err
	}
	layout.Version = ""
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err = encoder.Encode(layout); err == nil {
		err = write(m.config.File, out.Bytes())
	}
	if err != nil {
		m.state.Store(before)
		return "", err
	}
	m.stamp = m.fileStamp()
	return version(out.Bytes()), nil
}

// read [Private]: returns the content of the file, nil without a file.
func (m *Module) read() ([]byte, error) {
	if m.config.File == "" {
		return nil, nil
	}
	content, err := os.ReadFile(m.config.File)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return content, err
}

// version [Private]: a short name for this content, "" without a file.
func version(content []byte) string {
	if content == nil {
		return ""
	}
	return fmt.Sprintf("%.8x", sha256.Sum256(content))
}

// write [Private]: replaces a file in one step, a crash leaves the old one.
func write(path string, content []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".layout-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	_, err = file.Write(content)
	if err = errors.Join(err, file.Chmod(0o644), file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// show [Private]: checks all pages and shows them.
func (m *Module) show(layout Layout) error {
	if strings.Contains(layout.ThemeCSS+layout.CSS, "<") {
		return errors.New("layout-ui: css cannot have <")
	}
	pages := maps.Clone(m.config.Pages)
	if pages == nil {
		pages = map[string]Page{}
	}
	maps.Copy(pages, layout.Pages)
	ready := make(map[string]shown, len(pages))
	for path, page := range pages {
		html, own, err := m.render(path, page, pages, m.config.CSS+layout.ThemeCSS+layout.CSS)
		if err != nil {
			return fmt.Errorf("layout-ui: page %s: %w", path, err)
		}
		ready[path] = shown{html, own}
	}
	parts, err := m.place(layout.Parts, pages)
	if err != nil {
		return err
	}
	m.state.Store(&state{ready, parts, layout.ThemeCSS})
	return nil
}

// render [Private]: checks one page and returns its HTML; own reports if it has its own UI.
func (m *Module) render(path string, page Page, pages map[string]Page, css string) (html []byte, own bool, err error) {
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
	if page.RowHeight != "" && !length.MatchString(page.RowHeight) {
		return nil, false, errors.New("RowHeight is like 12px")
	}
	mostRows := 100
	if page.RowHeight != "" {
		mostRows = 5000
	}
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
		if item.Col < 0 || item.Row < 0 || item.Rows < 1 || item.Rows > mostRows || item.Row > mostRows || item.Width < 1 || max(item.Col, 1)-1+item.Width > page.Columns {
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
			own, cards[i].Own, cards[i].Wide = true, true, item.Width == page.Columns
		} else if err := checkUI(path, item.UI, pages); err != nil {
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
	grid := fmt.Sprintf("--columns:%d;--rows:%s;--gap:%s;--max:%s", page.Columns, strings.Join(tracks, " "), page.Gap, page.MaxWidth)
	if page.RowHeight != "" {
		grid = fmt.Sprintf("--columns:%d;--rows:none;--row-height:%s;--gap:%s;--max:%s", page.Columns, page.RowHeight, page.Gap, page.MaxWidth)
	}
	var out bytes.Buffer
	err = pageTemplate.Execute(&out, map[string]any{"Page": page, "Cards": cards, "Config": m.config, "CSS": template.CSS(css), "Data": cardData(css, page.Title), "JS": cardsPath,
		"Grid": template.CSS(grid)})
	return out.Bytes(), own, err
}

// checkUI [Private]: allows only addresses of this app, and no page inside itself.
func checkUI(path, ui string, pages map[string]Page) error {
	link, err := url.Parse(ui)
	if err != nil || link.Scheme != "" || link.Host != "" || !strings.HasPrefix(ui, "/") || strings.HasPrefix(ui, "//") || strings.Contains(ui, `\`) {
		return fmt.Errorf("UI is Self or an address of this app like /billing, not %q", ui)
	}
	other, isPage := pages[link.Path]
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
