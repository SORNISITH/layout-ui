package layoutui

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
)

//go:embed web/cards.js
var cardsJS []byte

//go:embed web/watch.js
var watchJS []byte

// AllPages [Public]: the key of Config.Parts for the pages without their own order.
const AllPages = "*"

// Content [Public]: the name of the <main> of a page, and the In of the parts inside it.
const Content = "content"

const (
	partColumns  = 12
	wideScreen   = "@media(min-width:60rem)"
	tabletScreen = "@media(min-width:37.5rem) and (max-width:59.99rem)"
	phoneScreen  = "@media(max-width:37.49rem)"
)

var (
	partName     = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	cardTemplate = template.Must(template.New("cards").Parse(`{{range .}}<iframe title="{{.Title}}" data-ui="{{.UI}}" data-part="{{.UI}}" data-height="{{.Height}}" data-css="{{.CSS}}"></iframe>{{end}}`))
)

// Part [Public]: one component of a page: <section part="popular"> of the page itself, or another UI as a card.
type Part struct {
	Part   string `json:"part,omitempty"`   // "navigation", the part="" in the HTML; "content" is <main>
	UI     string `json:"ui,omitempty"`     // "/auctions": a card in "content", instead of Part
	In     string `json:"in,omitempty"`     // "" = the page | "content" | "navigation": where it lives
	Width  int    `json:"width,omitempty"`  // 1 to 12 columns, all (default); in the page and in "content"
	Tablet int    `json:"tablet,omitempty"` // 1 to 12 columns from 600 to 959 px, all (default); in "content"
	Phone  int    `json:"phone,omitempty"`  // 1 to 12 columns below 600 px, all (default); in "content"
	Side   string `json:"side,omitempty"`   // "left" | "right": beside all others, with Width
	Hide   bool   `json:"hide,omitempty"`   // true: not shown
	Push   bool   `json:"push,omitempty"`   // true: this one and the next go to the right end of a bar
	Title  string `json:"title,omitempty"`  // of a card, for screen readers
	Height string `json:"height,omitempty"` // in "content": "" = as high as needed | "36rem": a card is always this high, a part at least
	CSS    string `json:"css,omitempty"`    // of a card
}

// placed [Private]: what one page gets.
type placed struct{ css, cards string }

// Preview [Public]: checks the parts and returns the CSS and the cards of one page, for an editor.
func (m *Module) Preview(path string, parts map[string][]Part) (css, cards string, err error) {
	all, err := m.place(parts, nil)
	if err != nil {
		return "", "", err
	}
	one, ok := all[path]
	if !ok {
		one = all[AllPages]
	}
	return one.css, one.cards, nil
}

// Parts [Public]: returns Config.Parts, for an editor.
func (m *Module) Parts() map[string][]Part { return maps.Clone(m.config.Parts) }

// place [Private]: checks all parts; a page takes each area from its own list, or from AllPages.
func (m *Module) place(saved map[string][]Part, pages map[string]Page) (map[string]placed, error) {
	parts := maps.Clone(m.config.Parts)
	if parts == nil {
		parts = map[string][]Part{}
	}
	maps.Copy(parts, saved)
	ready := make(map[string]placed, len(parts))
	for path, own := range parts {
		if path != AllPages && (!strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#")) {
			return nil, fmt.Errorf("layout-ui: parts of %q: the address is like /profile, /p/:slug or *", path)
		}
		areas := map[string][]Part{}
		for _, part := range own {
			areas[part.In] = append(areas[part.In], part)
		}
		if path != AllPages {
			rest := map[string][]Part{}
			for _, part := range parts[AllPages] {
				if _, has := areas[part.In]; !has {
					rest[part.In] = append(rest[part.In], part)
				}
			}
			maps.Copy(areas, rest)
		}
		one, err := placeAreas(path, areas, pages)
		if err != nil {
			return nil, fmt.Errorf("layout-ui: parts of %s: %w", path, err)
		}
		ready[path] = one
	}
	return ready, nil
}

// placeAreas [Private]: returns the CSS and the cards of one page.
func placeAreas(path string, areas map[string][]Part, pages map[string]Page) (placed, error) {
	var css strings.Builder
	var cards []Part
	seen := map[string]bool{}
	for _, area := range slices.Sorted(maps.Keys(areas)) {
		sides := map[string]bool{}
		for i, part := range areas[area] {
			name := cmp.Or(part.Part, part.UI)
			fail := func(text string) (placed, error) { return placed{}, fmt.Errorf("%s: %s", name, text) }
			switch {
			case area != "" && !partName.MatchString(area):
				return fail("In is like content")
			case (part.Part == "") == (part.UI == ""):
				return fail("needs Part or UI")
			case part.Part != "" && !partName.MatchString(part.Part), part.Part == Content && area != "", area != "" && part.Part == area:
				return fail("Part is like navigation")
			case seen[name]:
				return fail("is there two times")
			case part.Width < 0 || part.Width > partColumns || part.Side != "" && part.Width >= partColumns:
				return fail("Width is 1 to 12, less beside others")
			case min(part.Tablet, part.Phone) < 0 || max(part.Tablet, part.Phone) > partColumns:
				return fail("Tablet and Phone are 1 to 12")
			case part.Side != "" && part.Side != "left" && part.Side != "right", part.Side != "" && (sides[part.Side] || area != "" && area != Content || part.Part == Content):
				return fail(`Side is "left" or "right", one of each, in the page or in content`)
			case part.Height != "" && !length.MatchString(part.Height):
				return fail("Height is like 36rem")
			}
			seen[name], sides[part.Side] = true, part.Side != ""
			if part.UI != "" {
				if area != Content {
					return fail("a card is only in content")
				}
				if err := checkUI(path, part.UI, pages); err != nil {
					return placed{}, err
				}
				if !part.Hide {
					part.Title = cmp.Or(part.Title, part.UI)
					cards = append(cards, part)
				}
			}
			if part.Side != "" && part.Width == 0 {
				areas[area][i].Width = 2
			}
		}
		if left, right := sideWidth(areas[area], "left"), sideWidth(areas[area], "right"); left+right >= partColumns {
			return placed{}, errors.New("the two sides need less than 12 columns")
		}
		switch area {
		case "":
			placePage(&css, areas[area])
		case Content:
			placeContent(&css, areas[area])
		default:
			placeBar(&css, area, areas[area])
		}
	}
	var html bytes.Buffer
	if len(cards) > 0 {
		if err := cardTemplate.Execute(&html, cards); err != nil {
			return placed{}, err
		}
		css.WriteString("iframe[data-part]{display:block;width:100%;height:var(--height,var(--fit,24rem));border:0;background:none}")
	}
	return placed{css.String(), html.String()}, nil
}

// sideWidth [Private]: the columns of the part on this side, 0 without one.
func sideWidth(parts []Part, side string) int {
	for _, part := range parts {
		if part.Side == side && !part.Hide {
			return part.Width
		}
	}
	return 0
}

// selector [Private]: finds a part in the page and in the shadow root of a bar.
func (p Part) selector() string {
	if p.UI != "" {
		return fmt.Sprintf(`iframe[data-part=%q]`, p.UI)
	}
	if p.Part == Content {
		return "main"
	}
	return fmt.Sprintf("[part~=%s],::part(%s)", p.Part, p.Part)
}

// hide [Private]: writes the rule of a hidden part.
func hide(css *strings.Builder, part Part) bool {
	if part.Hide {
		fmt.Fprintf(css, "%s{display:none!important}", part.selector())
	}
	return part.Hide
}

// placePage [Private]: the big blocks: navigation, content, footer. Phones show them one below the other.
func placePage(css *strings.Builder, parts []Part) {
	body, at := "", slices.IndexFunc(parts, func(p Part) bool { return p.Part == Content })
	for _, part := range parts {
		if part.Part != Content {
			// only pages that have the part: the same rules go to every page of the app
			body += cmp.Or(map[bool]string{true: ","}[body != ""]) + ":is(body,.page):has(>[part~=" + part.Part + "])"
		}
	}
	if body == "" {
		return
	}
	if at < 0 {
		at = len(parts) // without the content in the list all parts are above it
	}
	body = ":is(" + body + ")"
	fmt.Fprintf(css, "%s{display:flex;flex-direction:column}body{min-height:100vh}%s>:is(main,.page){width:100%%;flex:1 0 auto}", body, body)
	left, right := sideWidth(parts, "left"), sideWidth(parts, "right")
	if left+right > 0 {
		fmt.Fprintf(css, "%s{%s{display:grid;grid-template-columns:repeat(12,minmax(0,1fr));align-content:start}%s>:is(main,.page){min-height:75vh}:where(%s)>*{grid-column:%d/%d;min-width:0}}", wideScreen, body, body, body, left+1, partColumns+1-right)
	}
	for i, part := range parts {
		if hide(css, part) || part.Part == Content {
			continue
		}
		// everything without a name stays beside the content, which has the order 0
		order := i - at
		if part.Side != "" {
			order = i - len(parts)
		}
		fmt.Fprintf(css, "%s{order:%d}", part.selector(), order)
		column := fmt.Sprintf("%d/%d", left+1, partColumns+1-right)
		if part.Side == "" {
			if left+right > 0 {
				fmt.Fprintf(css, "%s{%s{grid-column:%s}}", wideScreen, part.selector(), column)
			}
			continue
		}
		column = fmt.Sprintf("1/%d", left+1)
		if part.Side == "right" {
			column = fmt.Sprintf("%d/13", partColumns+1-right)
		}
		fmt.Fprintf(css, "%s{%s{grid-column:%s;grid-row:1/span 50;position:sticky;top:0;align-self:start;min-height:100vh;margin:0;padding:1rem;border-block:0;display:flex;flex-flow:column nowrap;align-items:stretch;justify-content:flex-start}}", wideScreen, part.selector(), column)
	}
}

// placeContent [Private]: the sections inside <main> on 12 columns. Phones show them one below the other.
func placeContent(css *strings.Builder, parts []Part) {
	left, right := sideWidth(parts, "left"), sideWidth(parts, "right")
	rest := partColumns - left - right
	fmt.Fprintf(css, "main:not([hidden]){display:flex;flex-direction:column}main>*{min-width:0}%s{main:not([hidden]){display:grid;grid-template-columns:repeat(12,minmax(0,1fr));column-gap:var(--nz-gap,12px);align-content:start}main>*{grid-column:%d/%d}}", wideScreen, left+1, partColumns+1-right)
	for i, part := range parts {
		if hide(css, part) {
			continue
		}
		order, column := i+1, fmt.Sprintf("span %d", min(cmp.Or(part.Width, rest), rest))
		if part.Side == "left" {
			order, column = i-len(parts), fmt.Sprintf("1/span %d;grid-row:1/span 50", left)
		} else if part.Side == "right" {
			order, column = i+len(parts), fmt.Sprintf("%d/span %d;grid-row:1/span 50", partColumns+1-right, right)
		}
		fmt.Fprintf(css, "%s{order:%d", part.selector(), order)
		if part.Height != "" {
			fmt.Fprintf(css, ";--height:%s", part.Height)
			if part.UI == "" {
				fmt.Fprintf(css, ";min-height:%s", part.Height)
			}
		}
		fmt.Fprintf(css, "}%s{%s{grid-column:%s}}", wideScreen, part.selector(), column)
	}
	placeSmall(css, tabletScreen, parts, func(p Part) int { return p.Tablet })
	placeSmall(css, phoneScreen, parts, func(p Part) int { return p.Phone })
}

// placeSmall [Private]: the widths on tablets or phones; without one the blocks stay below each other.
func placeSmall(css *strings.Builder, screen string, parts []Part, width func(Part) int) {
	if !slices.ContainsFunc(parts, func(p Part) bool { return width(p) > 0 }) {
		return
	}
	fmt.Fprintf(css, "%s{main:not([hidden]){display:grid;grid-template-columns:repeat(12,minmax(0,1fr));column-gap:var(--nz-gap,12px);align-content:start}main>*{grid-column:1/-1}", screen)
	for _, part := range parts {
		if !part.Hide {
			fmt.Fprintf(css, "%s{grid-column:span %d}", part.selector(), cmp.Or(width(part), partColumns))
		}
	}
	css.WriteString("}")
}

// placeBar [Private]: the order inside a bar or a footer; phones keep the order of the module.
func placeBar(css *strings.Builder, area string, parts []Part) {
	group := Part{Part: area + "-group"}
	fmt.Fprintf(css, "%s{%s{display:contents}}", wideScreen, group.selector())
	for i, part := range parts {
		if hide(css, part) {
			continue
		}
		push := ""
		if part.Push {
			push = ";margin-inline-start:auto"
		}
		fmt.Fprintf(css, "%s{%s{order:%d%s}}", wideScreen, part.selector(), i+1, push)
	}
}

// partsOf [Private]: returns what the page of this request gets.
func (s *state) partsOf(g *gin.Context) (one placed, ok bool) {
	for _, key := range []string{g.Request.URL.Path, g.FullPath(), AllPages} {
		if one, ok = s.parts[key]; ok {
			return one, true
		}
	}
	return one, false
}

// serveParts [Private]: runs the page and puts the CSS and the cards into its HTML.
func (m *Module) serveParts(g *gin.Context, one placed) {
	// A saved copy in the browser has the places from before; pictures and scripts keep their copy.
	if strings.Contains(g.GetHeader("Accept"), "text/html") {
		g.Request.Header.Del("If-None-Match")
		g.Request.Header.Del("If-Modified-Since")
	}
	page := &pageWriter{ResponseWriter: g.Writer}
	g.Writer = page
	defer func() { g.Writer = page.ResponseWriter }()
	g.Next()
	if !page.html {
		return
	}
	html := page.body.Bytes()
	put := func(before, text string) {
		if at := bytes.LastIndex(html, []byte(before)); at >= 0 && text != "" {
			html = slices.Concat(html[:at], []byte(text), html[at:])
		}
	}
	if one.cards != "" {
		start, _ := json.Marshal(cardData(m.config.CSS+m.ThemeCSS(), "-"))
		put("</main>", one.cards)
		put("</body>", `<script type="application/json" id="nz-cards">`+string(start)+`</script><script type="module" src="`+cardsPath+`"></script>`)
	}
	if m.watch != "" && !g.Request.URL.Query().Has(EditQuery) {
		put("</body>", m.hotReload())
	}
	// the first one: a page can have </head> in a text or script
	if at := bytes.Index(html, []byte("</head>")); at >= 0 {
		html = slices.Concat(html[:at], []byte(`<style id="nz-parts">`+one.css+`</style>`), html[at:])
	}
	// these describe the page without the parts
	for _, name := range []string{"Content-Length", "ETag", "Last-Modified"} {
		page.Header().Del(name)
	}
	_, _ = page.ResponseWriter.Write(html)
}

// EditQuery [Public]: marks the address of a page that is open in the editor.
const EditQuery = "nz-edit"

// pageWriter [Private]: keeps an HTML page until it is complete, everything else goes out at once.
type pageWriter struct {
	gin.ResponseWriter
	body bytes.Buffer
	html bool
}

// keep [Private]: reports if the answer is a page that has to be complete first.
func (w *pageWriter) keep() bool {
	if !w.html && !w.ResponseWriter.Written() {
		w.html = strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") && w.Header().Get("Content-Encoding") == "" && w.Status() != http.StatusPartialContent
	}
	return w.html
}

// Write [Public]: writes a part of the answer.
func (w *pageWriter) Write(data []byte) (int, error) {
	if w.keep() {
		return w.body.Write(data)
	}
	return w.ResponseWriter.Write(data)
}

// WriteString [Public]: like Write.
func (w *pageWriter) WriteString(data string) (int, error) { return w.Write([]byte(data)) }

// Flush [Public]: sends everything now, but not half a page.
func (w *pageWriter) Flush() {
	if !w.keep() {
		w.ResponseWriter.Flush()
	}
}

// WriteHeaderNow [Public]: sends the header now, but not of half a page.
func (w *pageWriter) WriteHeaderNow() {
	if !w.keep() {
		w.ResponseWriter.WriteHeaderNow()
	}
}

// Written [Public]: reports if the answer has begun.
func (w *pageWriter) Written() bool { return w.body.Len() > 0 || w.ResponseWriter.Written() }
