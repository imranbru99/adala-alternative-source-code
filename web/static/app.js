(() => {
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  $$('[data-toggle]').forEach(b => b.onclick = () => document.getElementById(b.dataset.toggle).classList.toggle('open'));
  $$('[data-submit]').forEach(s => s.onchange = () => s.form.submit());
  $$('[data-print]').forEach(b => b.onclick = () => print());
  const sent = new WeakMap();
  document.addEventListener('submit', e => {
    const b = e.submitter, f = e.target; if (b && b.dataset.confirm && !confirm(b.dataset.confirm)) return e.preventDefault();
    if (e.defaultPrevented || f.getAttribute('method') !== 'post') return;
    const what = [b?.getAttribute('formaction') || f.getAttribute('action'), ...[...new FormData(f)].map(([k, v]) => k + '=' + (v.name ?? v)), b?.name, b?.value].join('\n');
    if (sent.get(f) === what) return e.preventDefault(); // a double click sends the same form only once
    setTimeout(() => { if (!e.defaultPrevented) { sent.set(f, what); setTimeout(() => sent.delete(f), 10000); } });
  });
  const links = $$('aside nav a').filter(a => location.pathname === a.pathname || (!['/app', '/admin'].includes(a.pathname) && location.pathname.startsWith(a.pathname + '/')));
  if (links.length) links.at(-1).classList.add('on');
  if (document.body.classList.contains('app')) {
    const es = new EventSource('/app/live'); window.live = es;
    addEventListener('pagehide', () => es.close()); addEventListener('pageshow', e => { if (e.persisted) location.reload(); });
    es.addEventListener('notification', e => {
      const d = JSON.parse(e.data), u = $('#unread'); u.hidden = false; u.textContent = +(u.textContent || 0) + 1;
      const t = document.createElement('a'); t.className = 'toast'; t.textContent = d.title; t.href = d.href || '/app/notifications'; document.body.append(t); setTimeout(() => t.remove(), 6000);
    });
  }
})();
// labelling: number keys, places in a text, boxes on a picture
(() => {
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const el = (t, c, x) => { const e = document.createElement(t); if (c) e.className = c; if (x !== undefined) e.textContent = x; return e; };
  const seen = Date.now(), color = (pens, l) => 'c' + Math.max(0, pens.findIndex(p => p.dataset.pen === l)) % 8;
  $$('.labelform').forEach(f => f.addEventListener('submit', () => { if (f.elements.ms) f.elements.ms.value = Date.now() - seen; }));
  $$('[data-none]').forEach(n => n.closest('form').addEventListener('change', e => {
    if (e.target === n && n.checked) $$('input[name=a]', n.form).forEach(x => { if (x !== n) x.checked = false; });
    else if (e.target.name === 'a' && e.target !== n && e.target.checked) n.checked = false;
  }));
  const paint = (box, text, marks, cls, click) => { // positions count code points, as on the server
    const rs = [...text]; box.textContent = ''; let at = 0;
    [...marks].sort((a, b) => a.s - b.s || a.e - b.e).forEach(m => {
      if (m.e <= at) return; const s = Math.max(m.s, at);
      box.append(rs.slice(at, s).join('')); const k = el('mark', cls(m.l), rs.slice(s, m.e).join('')); k.title = m.l; if (click) k.onclick = () => click(m); box.append(k); at = m.e;
    });
    box.append(rs.slice(at).join(''));
  };
  const parse = s => { try { const v = JSON.parse(s); return Array.isArray(v) ? v : []; } catch { return []; } };
  const names = []; const shade = l => { let i = names.indexOf(l); if (i < 0) i = names.push(l) - 1; return 'c' + i % 8; };
  $$('[data-spans]').forEach(b => { const m = parse(b.dataset.spans).filter(x => x && x.s >= 0); if (m.length) paint(b, b.textContent, m, shade); });
  const frame = (pic, list, cls) => { $$('.bx', pic).forEach(x => x.remove()); list.forEach(m => { const d = el('div', 'bx ' + cls(m.l) + (m.y < 500 ? ' low' : '')); d.style.cssText = `left:${m.x / 100}%;top:${m.y / 100}%;width:${m.w / 100}%;height:${m.h / 100}%`; d.append(el('b', '', m.l)); pic.append(d); }); };
  $$('[data-boxes]').forEach(p => frame(p, parse(p.dataset.boxes), shade));
  $$('.marker,.boxer').forEach(root => {
    const pens = $$('.pen', root), out = $('input[name=a]', root), ul = $('.marks', root), cls = l => color(pens, l);
    let list = parse(root.dataset.mark), pen = pens[0], draw;
    const pick = p => { pen = p; pens.forEach(x => { x.classList.toggle('on', x === p); x.setAttribute('aria-pressed', x === p); }); };
    pens.forEach(p => p.onclick = () => pick(p)); if (pen) pick(pen);
    const show = word => { out.value = JSON.stringify(list); draw(); ul.textContent = ''; list.forEach(m => { const li = el('li', cls(m.l), m.l + (word ? ': ' + word(m) : '')), b = el('button', '', '×'); b.type = 'button'; b.setAttribute('aria-label', 'Remove ' + li.textContent); b.onclick = () => { list = list.filter(x => x !== m); show(word); }; li.append(b); ul.append(li); }); };
    if (root.classList.contains('marker')) {
      const box = $('.marktext', root), text = box.textContent, rs = [...text], word = m => rs.slice(m.s, m.e).join('');
      draw = () => paint(box, text, list, cls, m => { if (getSelection().isCollapsed) { list = list.filter(x => x !== m); show(word); } });
      const put = (s, e) => { while (s < e && /\s/.test(rs[s])) s++; while (e > s && /\s/.test(rs[e - 1])) e--; if (s < e && !list.some(m => m.s === s && m.e === e && m.l === pen.dataset.pen)) { list = list.filter(m => m.e <= s || m.s >= e); list.push({ s, e, l: pen.dataset.pen }); show(word); } };
      const take = () => { const g = getSelection(); if (!g.rangeCount || g.isCollapsed) return; const r = g.getRangeAt(0); if (!box.contains(r.startContainer) || !box.contains(r.endContainer)) return; const a = document.createRange(); a.selectNodeContents(box); a.setEnd(r.startContainer, r.startOffset); const s = [...a.toString()].length, e = s + [...r.toString()].length; g.removeAllRanges(); put(s, e); };
      box.addEventListener('mouseup', () => setTimeout(take)); box.addEventListener('touchend', () => setTimeout(take, 350));
      $('.find', root).addEventListener('keydown', e => { if (e.key !== 'Enter') return; e.preventDefault(); e.stopPropagation(); const q = [...e.target.value.trim()]; if (!q.length) return; for (let i = 0; i + q.length <= rs.length; i++) if (q.every((c, j) => rs[i + j] === c) && !list.some(m => m.s < i + q.length && m.e > i)) { put(i, i + q.length); e.target.value = ''; return; } e.target.select(); });
      show(word);
    } else {
      const pic = $('.canvas', root); let from; draw = () => frame(pic, list, cls);
      const lim = (v, a, b) => Math.min(b, Math.max(a, Math.round(v))), at = e => { const r = $('img', pic).getBoundingClientRect(); return [lim((e.clientX - r.left) / r.width * 1e4, 0, 1e4), lim((e.clientY - r.top) / r.height * 1e4, 0, 1e4)]; };
      const make = e => { const [x, y] = at(e); return { x: Math.min(x, from[0]), y: Math.min(y, from[1]), w: Math.abs(x - from[0]), h: Math.abs(y - from[1]), l: pen.dataset.pen }; };
      pic.addEventListener('pointerdown', e => { if (e.button) return; from = at(e); pic.setPointerCapture(e.pointerId); });
      pic.addEventListener('pointermove', e => { if (from) frame(pic, [...list, make(e)], cls); });
      pic.addEventListener('pointerup', e => { if (!from) return; const m = make(e); from = 0; if (m.w > 40 && m.h > 40) list.push(m); show(); });
      pic.addEventListener('pointercancel', () => { from = 0; show(); });
      $('[data-add]', root).onclick = () => { list.push({ x: 4000, y: 4000, w: 2000, h: 2000, l: pen.dataset.pen }); show(); pic.focus(); };
      pic.addEventListener('keydown', e => { const d = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key], m = list.at(-1); if (!d || !m) return; e.preventDefault(); if (e.shiftKey) { m.w = lim(m.w + d[0] * 100, 50, 1e4 - m.x); m.h = lim(m.h + d[1] * 100, 50, 1e4 - m.y); } else { m.x = lim(m.x + d[0] * 100, 0, 1e4 - m.w); m.y = lim(m.y + d[1] * 100, 0, 1e4 - m.h); } show(); });
      show();
    }
  });
  const work = $('[data-work]');
  if (work) {
    let sent = false; work.addEventListener('submit', e => { if (sent) e.preventDefault(); sent = true; }); addEventListener('pageshow', () => { sent = false; });
    $('[data-first]', work)?.focus();
    document.addEventListener('keydown', e => {
      if (e.ctrlKey || e.metaKey || e.altKey) return; const typing = e.target.matches('textarea,select,input:not([type=radio]):not([type=checkbox])');
      if (e.key === 'Escape') { e.target.blur(); return; }
      if (typing) return;
      if (/^[0-9]$/.test(e.key)) { const k = e.key === '0' ? $('[data-none]', work) : $$('[data-keys] input:not([data-none])', work)[e.key - 1], p = $$('.pen', work)[e.key - 1]; if (k) { k.type === 'checkbox' ? k.click() : (k.checked = true); e.preventDefault(); } else if (p) p.click(); }
      if (e.key === 'Enter' && !e.target.matches('button,a,summary')) { e.preventDefault(); work.requestSubmit($('button:not([name]):not([type])', work)); }
    });
  }
  const wait = $('[data-wait]');
  if (wait && window.live) window.live.addEventListener('project', e => { if (String(JSON.parse(e.data).id) === wait.dataset.wait) location.reload(); });
})();
