# layout-ui: Many UIs on one page for Go

**[Example](https://sornisith.github.io/example/layout-ui)**

Every block of a page is a component: move the navigation to the side, put two blocks beside each other, hide one. It also places the pages of your UI modules as cards on one grid. A page can be the parent: it keeps its own UI, sets where it goes, and puts other UIs beside it. Every UI still works alone on its own address.

![layout-ui](screenshot.png)

## Configuration

```go
// before Init of the UI modules
err := layoutui.New(layoutui.Config{Router: router, Pages: map[string]layoutui.Page{
	// parent: /profile keeps its own UI, with two children
	"/profile": {Items: []layoutui.Item{
		{UI: layoutui.Self, Col: 1, Row: 1, Width: 8, Rows: 2},
		{UI: "/billing", Col: 9, Row: 1, Width: 4},
		{UI: "/comments?topic=demo", Col: 9, Row: 2, Width: 4},
	}},
	// new page without its own UI
	"/account": {Title: "My account", Items: []layoutui.Item{{UI: "/billing", Width: 6}, {UI: "/files", Width: 6}}},
}}).Init()
```

### Config

| Field | Type | Default |
| --- | --- | --- |
| `Router` | `gin.IRouter` | required, the main router |
| `Pages` | `map[string]Page` | address -> grid; `Pages`, `Parts` or `File` is required |
| `Parts` | `map[string][]Part` | none; address, `"/p/:slug"` or `"*"` -> parts in their order |
| `File` | `string` | none; `"layout.config"`: parts, pages and theme saved by [layout-module-app](https://github.com/SORNISITH/layout-module-app), stronger than `Pages` |
| `Theme` | `string` | `"auto"`, `"light"`, `"dark"`; of the page, not of the cards |
| `Lang` | `string` | `"en"` |
| `CSS` | `string` | none; `:root{--bg:#fff}`, see Theme |

### Part

| Field | Type | Default |
| --- | --- | --- |
| `Part` | `string` | name in the HTML; `"content"` is `<main>`; `Part` or `UI` is required |
| `UI` | `string` | address of another page, only in the content |
| `In` | `string` | the page itself; `"content"`, `"navigation"`, `"footer"` |
| `Width` | `int` | all 12 columns; at the side `2` |
| `Tablet`, `Phone` | `int` | all 12 columns; in `content`, from 600 to 959 px and below 600 px |
| `Side` | `string` | none; `"left"`, `"right"`: stays there when you scroll |
| `Hide` | `bool` | `false` |
| `Push` | `bool` | `false`; to the right end of a bar |
| `Height` | `string` | as high as needed; `"36rem"`: a part in `content` is at least this high, a `UI` always |
| `Title`, `CSS` | `string` | only with `UI`, see Item |

### Page

| Field | Type | Default |
| --- | --- | --- |
| `Items` | `[]Item` | required; small screens show them in this order |
| `Title` | `string` | title of `Self` |
| `Columns` | `int` | `12`, at most `24` |
| `Gap` | `string` | `"12px"`, or `--nz-gap` of the theme |
| `MaxWidth` | `string` | `"90rem"` |
| `RowHeight` | `string` | rows as high as the UIs; `"12px"`: all rows the same, `Rows` sets the height of a card |

### Item

| Field | Type | Default |
| --- | --- | --- |
| `UI` | `string` | required; `layoutui.Self` or an address of this app |
| `Col`, `Row` | `int` | next free place; the first is `1` |
| `Width` | `int` | all columns |
| `Rows` | `int` | `1` |
| `Height` | `string` | as high as the UI, at most the window; `"full"` = no limit, with `RowHeight` the cards below move down; `"36rem"` = always this |
| `Title` | `string` | the address; for screen readers |
| `CSS` | `string` | none; for this card only |

## Parts of a page

```go
layoutui.Config{Router: router, Parts: map[string][]layoutui.Part{
	layoutui.AllPages: { // "*"
		{Part: "navigation", Side: "left", Width: 2},
		{Part: "content"},
		{Part: "footer"},
		{Part: "nav-cart", In: "navigation"}, // the cart first
		{Part: "nav-logo", In: "navigation"},
	},
	"/": {
		{Part: "categories", In: layoutui.Content, Width: 6}, // two blocks beside each other
		{Part: "popular", In: layoutui.Content, Width: 6},
		{UI: "/auctions", In: layoutui.Content}, // a page of another module
		{Part: "new", In: layoutui.Content, Hide: true},
	},
}}
```

Or with the mouse: [layout-module-app](https://github.com/SORNISITH/layout-module-app).

A module gives its blocks a name, nothing more:

```html
<header part="navigation"><a part="nav-logo">…</a><nav part="nav-links">…</nav></header>
<main>
  <section part="popular">…</section>
  <section part="new">…</section>
</main>
<footer part="footer">…</footer>
```

## Custom

```go
layoutui.Config{Router: router, File: "layout.config"} // drag and drop it on /layout-dev
```

```go
layoutui.Item{UI: "/billing", Width: 4, CSS: ".toolbar{display:none}"} // without the title
layoutui.Item{UI: "/ride", Height: "44rem"}                           // map, editor, PDF: give a height
```

```css
/* in your own UI: only when it is a card */
[data-card] header { display: none }
```

## Theme

Colors, font, gap, corners, borders and shadows come from [theme-ui](https://github.com/SORNISITH/theme-ui). Without it: the default look, light or dark.

```go
themeui.New(themeui.Config{Router: router, Theme: themeui.Nord}).Init() // all UI modules
layoutui.Config{CSS: themeui.Dracula.CSS()}   // only this one
```

## API

- `layoutui.New(config Config) *Module`
- `(m *Module) Init() error`
- `(m *Module) Layout() (Layout, error)`, `(m *Module) Save(layout Layout) (version string, err error)`: for an editor; `ErrChanged` if the file is newer
- `(m *Module) ThemeCSS() string`: the saved theme, for `themeui.Config{CSS: layout.ThemeCSS}`
- `(m *Module) Version() string`, `(m *Module) Watch(address string)`: hot reload while you develop, set by `layout-module-app`
- `(m *Module) Parts() map[string][]Part`, `(m *Module) Preview(path string, parts map[string][]Part) (css, cards string, err error)`: for an editor
- `(m *Module) Pages() map[string]Page`, `(m *Module) CSS() string`, `CardCSS`: for an editor

## Endpoints

| Method | Path | Returns |
| --- | --- | --- |
| `GET` | pages with `Self` | grid; the UI itself is on `?nz-card=1` |
| `GET` | pages without `Self` | grid |
| `GET` | `/layout-ui/cards.js` `/layout-ui/watch.js` | scripts |

## Limits

- A part stays in its group: a block of the content cannot go into the navigation.
- Below `60rem` wide: everything in one column, bars as the module made them.
- The `Tab` key follows the HTML, not the new order.
- Hidden is not secret: a hidden part is still in the HTML.
- A page made by JavaScript, like `/shop` of `ecommerce-ui`: only navigation, content and footer.
- `layout.config` changed by hand: shown at the next visit, no restart; with a mistake in it the old layout stays and the log says why.
- Every card is an iframe of the same app: 2 to 6 cards on a page are fine, not 30.
- `X-Frame-Options` must be `SAMEORIGIN` (default of `guard-api`), not `DENY`.
- Links to other pages, sign-in and payment open in the whole window.
- A grid cannot be a card in another grid.
- Not a lock: each UI checks its own user.
