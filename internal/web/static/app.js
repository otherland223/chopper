// @relation(R-SEE-1, R-SEE-2, R-FIND-1, R-FIND-2, R-UI-1, R-UI-2, scope=file)
'use strict';
const $ = id => document.getElementById(id);
const token = location.hash.slice(1) || sessionStorage.getItem('chopper') || '';
sessionStorage.setItem('chopper', token);
history.replaceState(null, '', '/');

const kinds = {
  you: 'You', incoming: 'Other sessions and tasks', claude: 'Claude', output: 'Tool output',
  summary: 'Summary', extra: 'Added by Claude Code',
};
let sessions = [], current = null, cut = new Set(), bare = new Set(), topics = [], found = [];

function el(tag, props = {}, ...children) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) k.includes('-') || k === 'role' ? e.setAttribute(k, v) : e[k] = v;
  e.append(...children);
  return e;
}
const size = n => n < 1000 ? String(n) : n < 10000 ? (n / 1000).toFixed(1) + 'k' : Math.round(n / 1000) + 'k';
const plural = (n, word) => `${n} ${word}${n === 1 ? '' : 's'}`;

async function api(path, body) {
  const r = await fetch('/api/sessions' + path, {
    method: body ? 'POST' : 'GET', body: body && JSON.stringify(body), headers: { 'X-Chopper-Token': token },
  });
  const data = await r.json();
  if (!r.ok) throw new Error(data.error);
  return data;
}
let errorTimer;
function fail(e) {
  $('error').textContent = e.message;
  $('error').hidden = false;
  clearTimeout(errorTimer);
  errorTimer = setTimeout(() => $('error').hidden = true, 9000);
}

function slab(turn, tag) {
  const s = el(tag, { className: 'slab' });
  s.style.flexGrow = Math.max(turn.tokens, 1);
  for (const k of Object.keys(kinds)) {
    if (!turn.byKind[k]) continue;
    const i = el('i', { className: k });
    i.style.flexGrow = turn.byKind[k];
    s.append(i);
  }
  return s;
}

function age(date) {
  const min = (Date.now() - new Date(date)) / 60000;
  return min < 1 ? 'just now' : min < 60 ? `${Math.floor(min)} min ago` : min < 2880 ? `${Math.floor(min / 60)} h ago` : `${Math.floor(min / 1440)} days ago`;
}

// The small strips are read only when their entry comes into view, because a session can have 100 MB.
const seen = new IntersectionObserver(entries => {
  for (const e of entries) {
    if (!e.isIntersecting) continue;
    seen.unobserve(e.target);
    api(`/${e.target.dataset.id}/strip`).then(turns => {
      e.target.replaceChildren(...turns.filter(t => t.tokens).map(t => slab(t, 'span')));
    }).catch(() => {});
  }
}, { rootMargin: '200px' });

function drawSessions() {
  const q = $('filter').value.toLowerCase();
  const list = sessions.filter(s => (s.title + ' ' + s.folder).toLowerCase().includes(q));
  $('sessions').replaceChildren(...list.map(s => {
    const strip = el('div', { className: 'strip', 'aria-hidden': 'true' });
    strip.dataset.id = s.id;
    seen.observe(strip);
    const b = el('button', { className: 'entry', onclick: () => open(s.id) },
      el('b', { textContent: s.title || 'No title' }),
      el('span', { textContent: `${s.folder.split('/').pop()}, ${size(s.measured)} tokens, ${age(s.changed)}` }), strip);
    b.dataset.id = s.id;
    if (current && current.id === s.id) b.setAttribute('aria-current', 'true');
    return b;
  }));
  if (!list.length) $('sessions').append(el('p', { className: 'quiet', textContent: sessions.length ? 'No session fits.' : 'No sessions found in ~/.claude/projects.' }));
}

async function open(id) {
  try {
    const s = await api('/' + id);
    current = s; cut.clear(); bare.clear(); topics = []; found = [];
  } catch (e) { return fail(e); }
  $('search').value = '';
  $('empty').hidden = true;
  $('session').hidden = false;
  $('title').textContent = current.title || 'No title';
  const n = current.turns.length - 1;
  $('facts').textContent = `${current.folder}. ${size(current.measured)} tokens in the last request, ${plural(n, 'turn')}` +
    (current.compacts ? `, compacted ${current.compacts === 1 ? 'once' : current.compacts + ' times'}. Older turns are only in the summary.` : '.');
  for (const b of document.querySelectorAll('.entry')) b.toggleAttribute('aria-current', false), b.dataset.id === id && b.setAttribute('aria-current', 'true');
  drawStrip(); drawTurns(); drawTopics(); update();
  $('main').scrollTop = 0;
  $('main').focus();
}

function drawStrip() {
  const totals = {};
  $('strip').replaceChildren(...current.turns.filter(t => t.tokens).map(t => {
    for (const k in t.byKind) totals[k] = (totals[k] || 0) + t.byKind[k];
    const s = slab(t, 'button');
    s.dataset.turn = t.number;
    s.setAttribute('aria-label', `Turn ${t.number}, about ${size(t.tokens)} tokens: ${t.title}`);
    s.onclick = () => toggle(cut, [t.number]);
    s.onmousemove = e => tip(t, e.clientX, e.clientY);
    s.onmouseleave = s.onblur = () => $('tip').hidden = true;
    s.onfocus = () => { if (s.matches(':focus-visible')) { const r = s.getBoundingClientRect(); tip(t, r.left, r.bottom); } };
    return s;
  }));
  $('legend').replaceChildren(...Object.keys(kinds).filter(k => totals[k]).map(k =>
    el('li', {}, el('i', { className: k }), `${kinds[k]} ${size(totals[k])}`)));
}

function tip(t, x, y) {
  $('tip').textContent = `${t.number}. ${t.title.slice(0, 120)} (about ${size(t.tokens)} tokens)`;
  $('tip').hidden = false;
  $('tip').style.left = Math.min(x + 12, innerWidth - $('tip').offsetWidth - 8) + 'px';
  $('tip').style.top = y + 16 + 'px';
}

function drawTurns() {
  $('turns').replaceChildren(...current.turns.filter(t => t.tokens).map(t => {
    const box = el('input', { type: 'checkbox', onchange: () => toggle(cut, [t.number]), 'aria-label': `Leave out turn ${t.number}` });
    const title = el('button', { className: 'open', textContent: t.title, 'aria-expanded': 'false' });
    const line = el('div', { className: 'line' }, box, el('span', { className: 'num', textContent: t.number }), title,
      el('span', { className: 'size', textContent: size(t.tokens) }));
    const out = t.byKind.output || 0;
    if (out > 1000) {
      const only = el('input', { type: 'checkbox', className: 'bare', onchange: () => toggle(bare, [t.number]) });
      line.append(el('label', { className: 'only' }, only, `Leave out only the tool output, ${size(out)}`));
    }
    const li = el('li', { className: 'turn' }, line);
    li.dataset.turn = t.number;
    title.onclick = () => {
      const was = li.querySelector('.parts');
      title.setAttribute('aria-expanded', String(!was));
      if (was) return was.remove();
      li.append(el('div', { className: 'parts' }, ...t.parts.map(p => el('div', { className: 'part p-' + p.kind },
        el('h3', { textContent: `${kinds[p.kind]}${p.label ? ', ' + p.label : ''}, ${size(p.tokens)}` }),
        el('pre', { textContent: p.text || '(picture)', tabIndex: 0 })))));
    };
    li.onmouseenter = () => mark(t.number, true);
    li.onmouseleave = () => mark(t.number, false);
    return li;
  }));
}
function mark(n, on) { $('strip').querySelector(`[data-turn="${n}"]`)?.classList.toggle('over', on); }

function toggle(set, numbers) {
  const all = numbers.every(n => set.has(n));
  for (const n of numbers) all ? set.delete(n) : set.add(n);
  update();
}

function update() {
  for (const s of $('strip').children) s.setAttribute('aria-pressed', String(cut.has(+s.dataset.turn)));
  for (const li of $('turns').children) {
    const n = +li.dataset.turn, gone = cut.has(n);
    li.classList.toggle('gone', gone);
    li.querySelector('input').checked = gone;
    const only = li.querySelector('.bare');
    if (only) only.checked = bare.has(n);
  }
  for (const b of $('topics').children) b.setAttribute('aria-pressed', String(topics[b.dataset.i].turns.every(n => cut.has(n))));
  const outputs = [...bare].filter(n => !cut.has(n));
  let saved = 0;
  for (const t of current.turns) saved += cut.has(t.number) ? t.tokens - t.stays : outputs.includes(t.number) ? t.byKind.output : 0;
  $('bar').hidden = !cut.size && !outputs.length;
  const what = [];
  if (cut.size) what.push(plural(cut.size, 'turn'));
  if (outputs.length) what.push(`the tool output of ${plural(outputs.length, 'turn')}`);
  $('sum').textContent = `Leaves out ${what.join(' and ')}, about ${size(saved)} of ${size(current.measured)} tokens.`;
}

function drawTopics() {
  $('topics').replaceChildren(...topics.map((t, i) => {
    const tokens = t.turns.reduce((sum, n) => sum + current.turns[n].tokens, 0);
    const b = el('button', { textContent: `${t.name}, ${plural(t.turns.length, 'turn')}, ${size(tokens)}`, onclick: () => toggle(cut, t.turns) });
    b.dataset.i = i;
    return b;
  }));
}

$('filter').oninput = drawSessions;
let searchTimer;
$('search').oninput = () => { clearTimeout(searchTimer); searchTimer = setTimeout(search, 200); };
async function search() {
  const q = $('search').value.trim(), id = current.id;
  let hits = [];
  try {
    if (q) hits = await api(`/${id}/find?text=${encodeURIComponent(q)}`);
  } catch (e) { return fail(e); }
  if (current.id !== id || $('search').value.trim() !== q) return; // an answer that came too late
  found = hits.filter(n => n < current.turns.length && current.turns[n].tokens);
  for (const li of $('turns').children) li.hidden = !!q && !found.includes(+li.dataset.turn);
  $('mark-found').hidden = !q;
  $('mark-found').disabled = !found.length;
  $('mark-found').textContent = found.length ? `Mark ${plural(found.length, 'turn')}` : 'Nothing found';
}
$('mark-found').onclick = () => { for (const n of found) cut.add(n); update(); };
$('find-topics').onclick = async () => {
  const b = $('find-topics'), id = current.id, text = b.textContent;
  b.disabled = true; b.textContent = 'Claude is reading…';
  try {
    const t = await api(`/${id}/topics`, {});
    if (current.id === id) { topics = t.map(x => ({ ...x, turns: x.turns.filter(n => n < current.turns.length) })).filter(x => x.turns.length); drawTopics(); update(); }
  } catch (e) { fail(e); }
  b.disabled = false; b.textContent = text;
};
$('clear').onclick = () => { cut.clear(); bare.clear(); update(); $('main').focus(); };
$('cut').onclick = async () => {
  $('cut').disabled = true;
  try {
    const r = await api(`/${current.id}/cut`, { turns: [...cut], outputs: [...bare], keys: Object.fromEntries([...cut, ...bare].map(n => [n, current.turns[n].key])) });
    $('done-text').textContent = `“${r.title}” has about ${size(r.removed)} tokens less. The original session is unchanged.${r.thinking ? " Claude’s hidden thinking after the cut is left out too, the answers stay." : ""} ${r.warning ? " Warning: " + r.warning : ""} Continue in a terminal:`;
    $('command').textContent = r.command;
    $('copy').textContent = 'Copy the command';
    $('open-copy').onclick = () => { $('done').close(); open(r.id); };
    $('done').showModal();
    sessions = await api('');
    drawSessions();
  } catch (e) { fail(e); }
  $('cut').disabled = false;
};
$('copy').onclick = async () => { await navigator.clipboard.writeText($('command').textContent); $('copy').textContent = 'Copied'; };
$('close').onclick = () => $('done').close();

api('').then(s => { sessions = s || []; drawSessions(); }).catch(e => { $('sessions').replaceChildren(); fail(e); });
