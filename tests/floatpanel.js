// Page test of the floating Lists panel. Run it TWICE on a throw-away workspace that holds one map,
// restarting the program in between:   node tests\ui.js <address> shot.png "" @tests\floatpanel.js
// First run: default place, drag, stay inside the window, resize, lists still work, shrink to a tab,
// small window. Second run: the place, size and tab state came back after the restart.
(async () => {
  const w = ms => new Promise(r => setTimeout(r, ms)), p = document.querySelector('#left'), bar = document.querySelector('#leftBar');
  const rect = () => { const r = p.getBoundingClientRect(); return { x: Math.round(r.left), y: Math.round(r.top), w: Math.round(r.width), h: Math.round(r.height) }; };
  const saved = async () => (await api('/api/ui')).lists || null;
  const fails = [], ok = (c, t) => { if (!c) fails.push(t); return c; };
  const ptr = (type, x, y) => bar.dispatchEvent(new PointerEvent(type, { bubbles: true, clientX: x, clientY: y, button: 0, pointerId: 1 }));
  const dragTo = (x, y) => { const r = p.getBoundingClientRect(),sx = r.left + 30, sy = r.top + 10; ptr('pointerdown', sx, sy); ptr('pointermove', sx + (x - r.left) / 2, sy + (y - r.top) / 2); ptr('pointermove', sx + x - r.left, sy + y - r.top); ptr('pointerup', sx + x - r.left, sy + y - r.top); };
  const inside = r => r.x >= 0 && r.y >= 0 && r.x + r.w <= innerWidth && r.y + r.h <= innerHeight;
  try {
    await w(800);
    const before = await saved();
    if (before) {   // ---- second run: after a restart
      const r = rect();
      ok(p.classList.contains('min') === before.min, 'tab state did not come back');
      ok(r.x === before.x && r.y === before.y, 'place did not come back: saved ' + before.x + ',' + before.y + ' shown ' + r.x + ',' + r.y);
      if (before.min) { ptr('pointerdown', r.x + 30, r.y + 10); ptr('pointerup', r.x + 30, r.y + 10); await w(200); }
      const r2 = rect();
      ok(r2.w === before.w && r2.h === before.h, 'size did not come back: saved ' + before.w + 'x' + before.h + ' shown ' + r2.w + 'x' + r2.h);
      ok(document.querySelectorAll('#mapsList li .nm').length > 0, 'the map list is empty');
      window.__done = { run: 'second', saved: before, shown: r2, fails }; return;
    }
    // ---- first run
    const out = { run: 'first' };
    const cw = document.querySelector('#canvasWrap').getBoundingClientRect(), d0 = rect(); out.default = d0;
    ok(document.querySelector('#centre').getBoundingClientRect().left === 0, 'the map area does not start at the window edge');
    ok(d0.x >= cw.left && d0.y >= cw.top && d0.x + d0.w <= cw.right && d0.y + d0.h <= cw.bottom, 'the default place is not over the map');
    ok(getComputedStyle(p).position === 'fixed' && getComputedStyle(document.querySelector('#leftBody')).overflowY === 'auto', 'not floating, or the lists do not scroll');
    // drag by the title bar
    dragTo(300, 140); await w(100); out.dragged = rect();
    ok(out.dragged.x === 300 && out.dragged.y === 140, 'drag: panel is at ' + out.dragged.x + ',' + out.dragged.y + ' not 300,140');
    dragTo(5000, 5000); await w(100); out.farOut = rect(); ok(inside(out.farOut), 'dragged far out: the panel left the window');
    dragTo(-900, -900); await w(100); ok(inside(rect()), 'dragged far up and left: the panel left the window');
    dragTo(300, 140); await w(100);
    // resize (the corner grip sets width and height like this)
    p.style.width = '340px'; p.style.height = '420px'; await w(900);
    let s = await saved(); out.savedAfterResize = s;
    ok(s && s.x === 300 && s.y === 140 && s.w === 340 && s.h === 420 && !s.min, 'place and size were not saved');
    p.style.width = '9000px'; await w(300); ok(inside(rect()), 'resized too wide: the panel left the window');
    p.style.width = '340px'; await w(300);
    // the lists still work
    const mapLi = document.querySelector('#mapsList li .nm');
    if (ok(!!mapLi, 'no map in the test workspace')) { mapLi.click(); for (let i = 0; i < 120 && !S.A; i++) await w(250); ok(S.A && S.A.name === mapLi.textContent && mapLi.parentElement.classList.contains('on'), 'clicking a map did not show it'); }
    await post('/api/case', { id: 'case-floatpanel-test', name: 'Float panel test', step: 2, reached: 2, status: 'open', updated: new Date().toISOString(), hours: 24, robot: '', box: [0, 0, 5, 5], map: '' });
    await gCases(); await w(200);
    const caseLi = [...document.querySelectorAll('#caseList li')].find(l => l.textContent.includes('Float panel test'));
    if (ok(!!caseLi, 'the saved case is not listed')) { ok(caseLi.querySelector('small').textContent === 'step 3', 'step label is "' + caseLi.querySelector('small').textContent + '"'); caseLi.click(); await w(800); ok(G && G.id === 'case-floatpanel-test' && document.querySelector('#caseList li.on'), 'clicking the case did not open it'); }
    const newLi = [...document.querySelectorAll('#caseList li')].pop();
    if (ok(newLi.textContent === '+ New case', '"+ New case" is missing')) { newLi.click(); await w(300); ok(G && G.id !== 'case-floatpanel-test', '"+ New case" did not start a new case'); }
    // shrink to a tab and back
    document.querySelector('#leftMin').click(); await w(700); out.tab = rect(); s = await saved();
    ok(p.classList.contains('min') && out.tab.h < 50 && out.tab.w < 160 && out.tab.x === 300 && out.tab.y === 140, 'the tab is ' + JSON.stringify(out.tab));
    ok(s.min && s.w === 340 && s.h === 420, 'tab state not saved, or the size was lost');
    ptr('pointerdown', 330, 150); ptr('pointermove', 331, 151); ptr('pointerup', 331, 151); await w(300); out.restored = rect();
    ok(!p.classList.contains('min') && out.restored.w === 340 && out.restored.h === 420, 'a click on the tab did not bring the panel back');
    // a smaller window pushes the panel in; a larger one lets it go back
    const dw = Object.getOwnPropertyDescriptor(window, 'innerWidth'), dh = Object.getOwnPropertyDescriptor(window, 'innerHeight');
    Object.defineProperty(window, 'innerWidth', { value: 500, configurable: true }); Object.defineProperty(window, 'innerHeight', { value: 380, configurable: true });
    dispatchEvent(new Event('resize')); await w(600); out.smallWindow = rect();
    ok(out.smallWindow.x + out.smallWindow.w <= 500 && out.smallWindow.y + out.smallWindow.h <= 380 && out.smallWindow.x >= 0 && out.smallWindow.y >= 0, 'small window: the panel is outside, ' + JSON.stringify(out.smallWindow));
    Object.defineProperty(window, 'innerWidth', dw); Object.defineProperty(window, 'innerHeight', dh);
    dispatchEvent(new Event('resize')); await w(600); out.largeAgain = rect();
    ok(out.largeAgain.x === 300 && out.largeAgain.y === 140 && out.largeAgain.w === 340 && out.largeAgain.h === 420, 'window large again: the panel did not go back, ' + JSON.stringify(out.largeAgain));
    // leave it as a tab for the second run
    document.querySelector('#leftMin').click(); await w(800); out.savedAtEnd = await saved();
    out.fails = fails; window.__done = out;
  } catch (e) { window.__done = { error: String(e && e.stack || e), fails }; }
})();
