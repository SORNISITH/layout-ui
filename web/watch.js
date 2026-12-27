(({ address, version }) => setInterval(async () => {
  if (!document.hidden) try { const r = await fetch(address); if (r.ok && await r.text() !== version) location.reload(); } catch {}
}, 700))(document.currentScript.dataset);
