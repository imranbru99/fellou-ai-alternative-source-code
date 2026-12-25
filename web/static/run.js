(() => {
  const w = document.getElementById('walk'); if (!w || !window.live) return;
  let t = 0; const again = () => { clearTimeout(t); t = setTimeout(() => { if (document.activeElement && /INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName)) return again(); location.reload(); }, 900); };
  window.live.addEventListener('run', e => { if (JSON.parse(e.data).id === +w.dataset.run) again(); });
  setTimeout(again, 15000);
})();
