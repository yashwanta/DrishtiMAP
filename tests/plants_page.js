// Page test of the plant list. Needs its OWN settings folder (start the program with APPDATA and
// USERPROFILE pointing at throw-away folders, never the real ones) and three stand-ins:
//   node tests\plants_standin.js 47911 "Test A"      node tests\plants_standin.js 47912 "Test B"
//   node tests\plants_standin.js 47913 silent
// Before the first start: a settings file of the old kind (only "workspace") whose workspace holds one map
// and a site.json joined to stand-in A; and a second folder whose site.json names the silent one (plant "Test Dead").
//   node tests\ui.js <address> shot.png "b=http://127.0.0.1:47912&deadws=<that second folder>" @tests\plants_page.js
// Run it TWICE, restarting the program in between. First run: take-over of the old settings, add a plant,
// switch, an unreachable plant, check all, rename, remove. Second run: the list and the selection came back.
(async () => {
  const w = ms => new Promise(r => setTimeout(r, ms)), q = new URLSearchParams(location.search);
  const fails = [], ok = (c, t) => { if (!c) fails.push(t); return c; }, res = {};
  const until = async (f, what, ms = 25000) => { const t0 = performance.now(); while (performance.now() - t0 < ms) { if (f()) return Math.round(performance.now() - t0); await w(40); } throw new Error('timed out waiting for ' + what); };
  const plant = n => (gPlants || []).find(p => p.name === n), state = n => (plant(n) || { status: {} }).status.state;
  const chip = n => [...document.querySelectorAll('#gPlantBar .chip')].find(c => c.textContent.includes(n));
  const act = a => document.querySelector('#tab-guided [data-act=' + a + ']');
  const maps = () => [...document.querySelectorAll('#mapsList li .nm')].map(e => e.textContent);
  const cases = () => [...document.querySelectorAll('#caseList li .nm')].map(e => e.textContent);
  const dlgOk = async fill => { await until(() => document.querySelector('#dlg').open, 'the dialog'); if (fill) fill(document.querySelector('#dlgBody')); document.querySelector('#dlgOk').click(); };
  const shown = () => gSiteData && !gBusy && (act('addplant') || act('join')) && !gPlants.some(p => p.status.state === 'checking');   // the card is drawn with the result of the check
  const settled = n => until(() => plant(n) && plant(n).active && shown(), n + ' selected and checked');
  const list = () => gPlants.map(p => p.name + (p.active ? '*' : '') + ' ' + p.status.state + (p.checked ? ' todo=' + p.todo : ''));
  try {
    await until(() => gPlants && gPlants.length && shown(), 'the first check');
    if (gPlants.length > 1) {   // ---- second run: after a restart
      res.run = 'second'; res.atStart = list();
      ok(gPlants.map(p => p.name).join('|') === 'Test A|B renamed', 'the list did not come back: ' + res.atStart);
      ok(plant('B renamed') && plant('B renamed').active, 'the selected plant did not come back');
      ok(maps().length === 0, 'plant B shows maps: ' + maps());
      res.checkedAtStartMs = await until(() => state('Test A') === 'ok' && state('B renamed') === 'ok', 'both plants asked at the start', 6000);
      chip('Test A').click(); await settled('Test A');
      ok(maps().includes('FLOATTEST') && cases().includes('Case of plant A'), 'plant A lost its map or case: ' + maps() + ' / ' + cases());
      chip('B renamed').click(); await settled('B renamed');
      res.fails = fails; window.__done = res; return;
    }
    // ---- first run. A: the old settings became the first plant
    res.run = 'first'; res.takenOver = list();
    ok(gPlants.length === 1 && plant('Test A') && plant('Test A').active && state('Test A') === 'ok', 'old settings not taken over as plant Test A: ' + res.takenOver);
    ok(document.querySelector('#tab-guided .gcard b').textContent === 'Plant: Test A', 'card title is "' + document.querySelector('#tab-guided .gcard b').textContent + '"');
    ok(maps().includes('FLOATTEST'), 'plant A does not show its map');
    const wsA = S.state.workspace;
    await post('/api/case', { id: 'case-plant-a', name: 'Case of plant A', step: 1, reached: 1, status: 'open', updated: new Date().toISOString(), hours: 24, robot: '', box: [0, 0, 5, 5], map: '' });
    await gCases();
    // B: add a plant; it gets its own, empty folder
    ok(!act('join'), 'a plant that has its server must not offer Join a site'); act('addplant').click(); await dlgOk(b => { b.querySelector('input').value = q.get('b'); });
    await settled('Test B'); await w(200); res.afterAdd = list(); res.folderB = S.state.workspace;
    ok(S.state.workspace !== wsA && /plants.Test B$/.test(S.state.workspace), 'plant B did not get its own folder: ' + S.state.workspace);
    ok(maps().length === 0 && !cases().includes('Case of plant A') && S.A === null, 'plant B shows things of plant A: ' + maps() + ' / ' + cases());
    // C: a plant whose server does not answer. Selecting it works, and leaving it does not wait for its check
    await post('/api/workspace', { path: q.get('deadws') }); gPlantChanged();
    await until(() => plant('Test Dead') && plant('Test Dead').active, 'the unreachable plant selected'); await until(() => gBusy, 'its check to start', 5000); await w(400);
    res.deadCheckRunningWhenLeaving = gBusy;
    chip('Test A').click();
    res.switchAwayMs = await until(() => plant('Test A') && plant('Test A').active && maps().includes('FLOATTEST'), 'switch from the unreachable plant to A', 9000);
    ok(res.deadCheckRunningWhenLeaving && res.switchAwayMs < 3000, 'leaving the unreachable plant took ' + res.switchAwayMs + ' ms (its check was running: ' + res.deadCheckRunningWhenLeaving + ')');
    await settled('Test A');
    ok(cases().includes('Case of plant A') && S.state.workspace === wsA, 'back on A: case or folder wrong');
    ok(!/stopped/.test(document.querySelector('#out').textContent), 'the output shows the stopped check: ' + document.querySelector('#out').textContent.slice(0, 80));
    // D: check all. The reachable ones are marked while the unreachable one is still being asked
    act('checkall').click();
    await until(() => state('Test Dead') === 'checking', 'the unreachable plant being asked', 3000);
    res.othersAnsweredMs = await until(() => state('Test A') === 'ok' && state('Test B') === 'ok', 'A and B answered', 3000);
    ok(state('Test Dead') === 'checking', 'A and B were only marked after the unreachable plant gave up');
    res.deadMarkedMs = res.othersAnsweredMs + await until(() => state('Test Dead') === 'down', 'the unreachable plant marked', 9000);
    ok(res.deadMarkedMs < 7000 && chip('Test Dead').textContent.includes('unreachable') && chip('Test A').textContent.includes('Test A'), 'marks after check all: ' + list());
    res.afterCheckAll = list();
    // E: rename
    chip('Test B').click(); await settled('Test B');
    act('prename').click(); await dlgOk(b => { b.querySelector('input').value = 'B renamed'; });
    await until(() => plant('B renamed') && chip('B renamed'), 'the new name');
    ok(document.querySelector('#tab-guided .gcard b').textContent === 'Plant: B renamed' && plant('B renamed').sitePlant === 'Test B' && S.state.workspace === res.folderB, 'rename changed more than the name');
    // F: remove the unreachable plant (its folder must stay; the runner checks that)
    chip('Test Dead').click(); await settled('Test Dead');
    res.deadCard = [...document.querySelectorAll('#tab-guided .gcard .gt tr')].map(r => r.textContent).join(' | ').slice(0, 200);
    ok(/did not answer within 8 seconds/.test(res.deadCard), 'the card of the unreachable plant says: ' + res.deadCard);
    act('premove').click(); await dlgOk();
    await until(() => gPlants.length === 2 && !plant('Test Dead'), 'the plant removed'); await until(() => gPlants.some(p => p.active) && shown(), 'the next plant checked');
    ok(plant('Test A').active, 'after removing the selected plant another one must be selected: ' + list());
    // leave B selected for the second run
    chip('B renamed').click(); await settled('B renamed');
    res.atEnd = list(); res.fails = fails; window.__done = res;
  } catch (e) { window.__done = { error: String(e && e.stack || e), fails, res, plants: gPlants && list() }; }
})();
