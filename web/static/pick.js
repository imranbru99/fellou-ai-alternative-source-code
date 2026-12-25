// Runs inside the page copy. It only reports the number of the place that was clicked, and shows marks.
(() => {
  const at = n => document.querySelector('[data-n="' + (n | 0) + '"]');
  const still = document.body.dataset.at;
  if (still !== undefined) { const e = at(still); if (e) { e.classList.add('picked'); e.scrollIntoView({ block: 'center' }); } return; }
  let marks = {}, over = null;
  const clear = () => document.querySelectorAll('.like,.picked').forEach(e => e.classList.remove('like', 'picked'));
  addEventListener('message', e => {
    if (e.source !== parent || !e.data || typeof e.data !== 'object') return;
    const d = e.data;
    if (d.marks) { for (const n in marks) { const x = at(n); if (x) x.classList.remove('m' + marks[n]); } marks = d.marks; for (const n in marks) { const x = at(n); if (x) x.classList.add('m' + (marks[n] | 0)); } }
    if (d.like) { clear(); d.like.forEach(n => { const x = at(n); if (x) x.classList.add('like'); }); (d.picked || []).forEach(n => { const x = at(n); if (x) x.classList.add('picked'); }); }
    if (d.to !== undefined) { const x = at(d.to); if (x) x.scrollIntoView({ block: 'center' }); }
  });
  addEventListener('mouseover', e => { if (over) over.classList.remove('over'); over = e.target.closest('[data-n]'); if (over) over.classList.add('over'); });
  addEventListener('mouseout', () => { if (over) over.classList.remove('over'); over = null; });
  addEventListener('click', e => { e.preventDefault(); const x = e.target.closest('[data-n]'); if (x) parent.postMessage({ way: 'point', n: +x.dataset.n }, '*'); }, true);
  parent.postMessage({ way: 'ready' }, '*');
})();
