const { mark, title, theme, css } = JSON.parse(document.getElementById('nz-cards').textContent);
const asCard = url => { url = new URL(url); url.searchParams.set(mark, '1'); return url.href; };

// grow: on an even grid a card with the height "full" takes more rows, and only the cards under it move down.
const even = document.querySelector('main.even'), cards = [...document.querySelectorAll('iframe[data-ui]')].map(frame => {
  const [row, rows] = frame.style.getPropertyValue('--row').split('/span '), [col, width] = frame.style.getPropertyValue('--col').split('/span ');
  return { frame, row: +row, rows: +rows, col: +col, width: +width, now: +rows, times: 0, last: 0, waits: 0, wait: 0 };
});
function grow(frame, high, again) {
  const card = cards.find(c => c.frame === frame), s = getComputedStyle(even), gap = parseFloat(s.rowGap) || 0;
  const now = Math.max(card.rows, Math.ceil((high + gap) / (parseFloat(s.gridAutoRows) + gap)));
  if (now === card.now) return;
  // a UI that is always a bit higher than its window would grow for ever: after 5 fast changes one each 600 ms, 10 at most
  const time = performance.now();
  if (!again) { card.times = time - card.last < 500 ? card.times + 1 : 0; if (!card.times) card.waits = 0; }
  card.last = time;
  if (card.times > 5 && !again) {
    if (!card.wait && card.waits < 10) { card.waits++; card.wait = setTimeout(() => { card.wait = 0; grow(frame, frame.contentDocument.documentElement.offsetHeight, true); }, 600); }
    return;
  }
  card.now = now;
  const done = [];
  for (const c of [...cards].sort((a, b) => a.row - b.row)) {
    c.at = Math.max(c.row, ...done.filter(o => o.row + o.rows <= c.row && o.col < c.col + c.width && c.col < o.col + o.width).map(o => o.at + o.now + c.row - o.row - o.rows));
    c.frame.style.setProperty('--row', `${c.row ? c.at : 'auto'}/span ${c.now}`);
    if (c.row && c.col) done.push(c);
  }
}

for (const frame of document.querySelectorAll('iframe[data-ui]')) {
  const start = new URL(frame.dataset.ui || location.href, location.origin);
  // go: only the UI itself stays in its card, every other address opens in the whole window.
  const go = url => url.origin === location.origin && url.pathname === start.pathname ? frame.src = asCard(url) : location.assign(url);
  let sizes;
  frame.onload = () => {
    let win, doc;
    try { win = frame.contentWindow; doc = win.document; } catch { return; }
    if (!doc || win.location.origin !== location.origin) return;
    if (win.location.pathname !== start.pathname) return go(new URL(win.location.href));
    doc.documentElement.dataset.card = '';
    if ('own' in frame.dataset) doc.documentElement.dataset.own = ''; // keeps its own size of letters
    // the theme goes after the theme of the app and before the module, so the config of a module is stronger
    if (theme) {
      const style = Object.assign(doc.createElement('style'), { textContent: theme }), app = doc.getElementById('nz-theme');
      app ? app.after(style) : doc.head.prepend(style);
    }
    doc.head.append(Object.assign(doc.createElement('style'), { textContent: css + frame.dataset.css }));
    const leaves = url => /^https?:$/.test(url.protocol) && !url.searchParams.has(mark);
    if (win.navigation) win.navigation.addEventListener('navigate', event => {
      const url = new URL(event.destination.url);
      if (event.destination.sameDocument || !event.cancelable || event.formData || event.downloadRequest != null || !leaves(url)) return;
      event.preventDefault(); go(url);
    });
    else doc.addEventListener('click', event => {
      const a = event.composedPath().find(e => e.href), url = a && new URL(a.href);
      if (event.defaultPrevented || event.button || event.ctrlKey || event.metaKey || event.shiftKey || !a || a.target || a.hasAttribute('download') || a.getAttribute('href').startsWith('#') || !leaves(url)) return;
      event.preventDefault(); go(url);
    });
    if (!frame.style.getPropertyValue('--height')) {
      const fit = () => { const high = doc.documentElement.offsetHeight; frame.style.setProperty('--fit', high + 'px'); if (even && frame.dataset.height === 'full') grow(frame, high); };
      sizes?.disconnect(); sizes = new ResizeObserver(fit); sizes.observe(doc.documentElement); fit();
    }
    if ('own' in frame.dataset) {
      if (!title) document.title = doc.title;
      // The address of the window follows the UI: /shop#/p/12
      win.addEventListener('hashchange', () => history.replaceState(null, '', location.pathname + location.search + win.location.hash));
    }
    frame.classList.add('ready');
  };
  frame.src = asCard(start);
}
