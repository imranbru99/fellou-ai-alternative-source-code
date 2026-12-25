(() => {
  const box = document.getElementById('draw'); if (!box) return;
  const $ = s => box.querySelector(s), $$ = s => [...box.querySelectorAll(s)];
  const frame = $('#copy'), offer = $('#offer'), hint = $('#hint'), first = hint.innerHTML;
  const cols = JSON.parse(box.dataset.cols || '[]') || [], marks = JSON.parse(box.dataset.marks || '{}');
  const lost = box.dataset.lost === 'true', copy = +box.dataset.copy, base = '/app/routes/' + box.dataset.route + '/';
  let mode = 'value', nodes = [], more = false, edit = '', options = [], turn = 0;
  const tell = d => frame && frame.contentWindow.postMessage(d, '*');
  const say = (t, bad) => { hint.textContent = t; hint.classList.toggle('bad', !!bad); };
  const field = n => offer.elements[n];
  const close = () => { offer.hidden = true; nodes = []; more = false; edit = ''; mode = 'value'; options = []; turn++; hint.innerHTML = first; hint.classList.remove('bad'); $$('[data-mode]').forEach(b => b.classList.remove('on')); tell({ like: [], picked: [] }); };
  async function ask(body) {
    const t = ++turn; hint.classList.remove('bad');
    try {
      const r = await fetch(base + 'point', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ copy, ...body }) });
      const d = r.ok ? await r.json() : { error: 'This did not work. Load the page again.' };
      return t === turn ? d : null;
    } catch { return t === turn ? { error: 'The server cannot be reached.' } : null; }
  }
  const text = (tag, s, c) => { const e = document.createElement(tag); e.textContent = s; if (c) e.className = c; return e; };
  function samples(o) {
    const link = mode !== 'value';
    offer.querySelector('h3').textContent = mode === 'next' ? 'This link leads to the next page' : mode === 'follow' ? `Found in ${o.count} of ${o.of} entries` : o.from === 'entry' ? `Found in ${o.count} of ${o.of} entries` : o.from === 'inner' ? `Found on ${o.count} of ${o.of} pages` : 'One value for the whole page';
    const ul = offer.querySelector('.samples'); ul.replaceChildren(...o.samples.slice(0, link ? 2 : 5).map(s => { const li = text('li', s.v || '(empty)'); if (s.raw && s.raw !== s.v) li.append(text('small', ' from “' + s.raw + '”')); if (s.ask) li.append(text('small', ' ' + s.ask, 'ask')); return li; }));
    const p = offer.querySelector('.personal'); p.hidden = !o.personal; p.textContent = o.personal ? 'This looks like data about people (' + o.personal + '). You will be asked to confirm that you may collect it.' : '';
    tell({ like: o.marks || [], picked: nodes });
  }
  function show(i) {
    const o = options[i], old = edit && cols.find(c => c.id === edit);
    for (const k of ['from', 'rule', 'entries', 'take', 'kind', 'after', 'before', 'format', 'order']) field(k).value = o[k] || '';
    field('name').value = old ? old.name : o.name; field('id').value = edit;
    if (old && !lost) for (const k of ['take', 'kind', 'before', 'format', 'order']) field(k).value = old[k] || '';
    samples(o);
    const plain = mode === 'value';
    offer.querySelector('.fields').hidden = !plain; field('name').required = plain; offer.querySelector('.second').hidden = !plain || lost;
    field('what').value = plain ? '' : mode;
    const which = offer.querySelector('.which'); which.hidden = !lost; offer.querySelectorAll('.fields>:not(.which)').forEach(e => e.hidden = lost);
    offer.action = base + (plain ? (lost ? 'entries' : 'columns') : 'links');
    if (lost) field('id').value = field('which').value;
    const others = offer.querySelector('.others'); others.hidden = options.length < 2;
    others.replaceChildren(text('small', 'It can also be read as'), ...options.map((x, k) => { const b = text('button', x.from === 'entry' ? `${x.count} of ${x.of} entries` : 'only this one', k === i ? 'on' : ''); b.type = 'button'; b.onclick = () => show(k); return b; }));
    offer.hidden = false;
    if (old && !lost) measure();
  }
  async function point(more_) {
    say('Looking…');
    const d = await ask({ mode, nodes: more_.text ? nodes : nodes, text: more_.text || '', fresh: lost }); if (!d) return;
    if (d.error) { say(d.error, true); nodes.pop(); if (!nodes.length) tell({ like: [], picked: [] }); return; }
    nodes = d.nodes; options = d.options; show(0);
    say(more ? 'Both examples are used.' : 'Look at the marks on the page. Are these the right ones?'); more = false;
    offer.scrollIntoView({ block: 'nearest' });
  }
  async function measure() {
    if (mode !== 'value' || lost) return;
    const t = {}; for (const k of ['from', 'rule', 'entries', 'take', 'kind', 'after', 'before', 'format', 'order', 'name']) t[k] = field(k).value;
    const d = await ask({ mode, try: t }); if (!d) return;
    if (d.error) say(d.error, true); else samples(d.options[0]);
  }
  addEventListener('message', e => {
    if (!frame || e.source !== frame.contentWindow || !e.data) return;
    if (e.data.way === 'ready') tell({ marks });
    if (e.data.way === 'point' && Number.isInteger(e.data.n)) { if (!more) nodes = []; nodes.push(e.data.n); point({}); }
  });
  const typed = $('#typed'); if (typed) typed.onsubmit = e => { e.preventDefault(); const t = typed.elements.text.value.trim(); if (!t) return; if (!more) nodes = []; point({ text: t }); };
  offer.querySelector('.drop').onclick = close;
  offer.querySelector('.second').onclick = () => { more = true; say('Point at a second value of the same kind, in another entry.'); };
  offer.addEventListener('change', e => { if (e.target.name === 'which') field('id').value = e.target.value; else if (e.target.name) measure(); });
  $$('[data-mode]').forEach(b => b.onclick = () => { close(); mode = b.dataset.mode; b.classList.add('on'); say(mode === 'next' ? 'Click the link that leads to the next page of the list.' : 'Click the link inside one entry that leads to its own page.'); });
  $$('[data-edit]').forEach(b => b.onclick = () => {
    close(); const c = cols.find(x => x.id === b.dataset.edit); if (!c) return; edit = c.id;
    if ((c.from === 'inner') === (box.dataset.on === 'list')) { say('This column is read on the other page. Open it above, then choose Edit again.', true); edit = ''; return; }
    if (b.closest('.lost')) { say(`Point at the value for “${c.name}”.`); return; }
    options = [{ ...c, count: 0, of: 0, samples: [], marks: [] }]; show(0); say('Change how the value is read, or point at another place on the page.');
  });
})();
