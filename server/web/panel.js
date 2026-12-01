'use strict';
// The Lists panel (cases, maps, candidates, recordings, robots) floats over the map: drag it by its
// title bar, resize it from the bottom right corner, shrink it to a small tab. Its place, size and
// state are kept in the workspace (ui.json) and come back at the next start.
const PN = { p: $('#left'), bar: $('#leftBar'), at: null, shown: { w: 0, h: 0 }, saveT: 0, MINW: 190, MINH: 120 };
const pnLim = (v, lo, hi) => Math.max(lo, Math.min(hi, v));
// first start: top left of the map, just under the legend
function pnDefault() { const r = $('#canvasWrap').getBoundingClientRect(); return { x: Math.round(r.left) + 8, y: Math.round(r.top) + 34, w: 270, h: pnLim(Math.round(r.height) - 44, PN.MINH, 560), min: false }; }
// PN.at is what the user chose; a small window only changes what is shown, so the panel comes back when the window grows again
function pnPlace() {
  if (!PN.at) return;
  if (PN.auto) PN.at = Object.assign(pnDefault(), { min: PN.at.min });   // never moved by the user: follow the map area
  const a = PN.at, p = PN.p;
  p.classList.toggle('min', a.min);
  $('#leftMin').textContent = a.min ? '▸' : '–'; $('#leftMin').title = a.min ? 'Show the lists' : 'Shrink to a small tab';
  PN.bar.title = a.min ? 'Click to show the lists. Drag to move.' : 'Drag to move. Drag the bottom right corner to resize.';
  if (!a.min) { p.style.maxWidth = p.style.maxHeight = ''; p.style.width = pnLim(a.w, Math.min(PN.MINW, innerWidth), innerWidth) + 'px'; p.style.height = pnLim(a.h, Math.min(PN.MINH, innerHeight), innerHeight) + 'px'; }
  const w = p.offsetWidth, h = p.offsetHeight, x = pnLim(a.x, 0, Math.max(0, innerWidth - w)), y = pnLim(a.y, 0, Math.max(0, innerHeight - h));
  p.style.left = x + 'px'; p.style.top = y + 'px';
  if (!a.min) { p.style.maxWidth = (innerWidth - x) + 'px'; p.style.maxHeight = (innerHeight - y) + 'px'; PN.shown = { w, h }; }
}
function pnSave() { PN.auto = false; clearTimeout(PN.saveT); PN.saveT = setTimeout(() => { const a = PN.at; post('/api/ui', { lists: { x: a.x, y: a.y, w: a.w, h: a.h, min: a.min } }).catch(() => { }); }, 300); }
function pnToggle() { PN.at.min = !PN.at.min; pnPlace(); pnSave(); }
async function panelLoad() {
  let u = null; try { u = (await api('/api/ui')).lists; } catch (e) { }
  PN.auto = !(u && [u.x, u.y, u.w, u.h].every(Number.isFinite));
  PN.at = PN.auto ? pnDefault() : { x: u.x, y: u.y, w: u.w, h: u.h, min: !!u.min };
  pnPlace();
}
PN.bar.addEventListener('pointerdown', e => {
  if (!PN.at || e.button !== 0 || e.target.closest('button')) return;
  const r = PN.p.getBoundingClientRect(), dx = e.clientX - r.left, dy = e.clientY - r.top, x0 = e.clientX, y0 = e.clientY; let moved = false;
  try { PN.bar.setPointerCapture(e.pointerId); } catch (x) { }
  const mv = m => {
    if (!moved && Math.hypot(m.clientX - x0, m.clientY - y0) < 4) return;   // a small shake is still a click
    moved = true; PN.auto = false; PN.at.x = Math.round(m.clientX - dx); PN.at.y = Math.round(m.clientY - dy); pnPlace();
    PN.at.x = PN.p.offsetLeft; PN.at.y = PN.p.offsetTop;
  };
  const up = () => { PN.bar.removeEventListener('pointermove', mv); PN.bar.removeEventListener('pointerup', up); PN.bar.removeEventListener('pointercancel', up); if (moved) pnSave(); else if (PN.at.min) pnToggle(); };
  PN.bar.addEventListener('pointermove', mv); PN.bar.addEventListener('pointerup', up); PN.bar.addEventListener('pointercancel', up);
});
$('#leftMin').onclick = pnToggle;
// the corner grip changes the size without telling the page: notice it here
new ResizeObserver(() => {
  const a = PN.at; if (!a || a.min) return;
  const w = PN.p.offsetWidth, h = PN.p.offsetHeight; if (w === PN.shown.w && h === PN.shown.h) return;
  a.w = w; a.h = h; PN.shown = { w, h }; pnSave();
}).observe(PN.p);
addEventListener('resize', pnPlace);
new ResizeObserver(pnPlace).observe($('#canvasWrap'));   // the step bar or the output area changed the map area
if (!HELPWIN) panelLoad();
