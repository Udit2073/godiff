/* API Regression Monitor front end. DOM is built with textContent only (no innerHTML with data). */
(function () {
  'use strict';
  var $ = function (id) { return document.getElementById(id); };
  var el = function (tag, cls, txt) { var e = document.createElement(tag); if (cls) e.className = cls; if (txt != null) e.textContent = txt; return e; };
  var st = { sessions: [], cur: null, cmp: null, tab: 'diff', dirty: false, preview: null, poll: null, bodies: {} };
  var busyCount = 0;

  function busy(on) {
    busyCount += on ? 1 : -1;
    if (busyCount < 0) busyCount = 0;
    document.body.classList.toggle('rgbusy', busyCount > 0);
    document.body.classList.toggle('loading', busyCount > 0);
    buttons();
  }
  function say(m, bad) { var s = $('rgStatus'); s.textContent = m; s.style.color = bad ? 'var(--red)' : ''; }
  function api(method, path, body) {
    var o = { method: method, headers: {} };
    if (body !== undefined) { o.headers['Content-Type'] = 'application/json'; o.body = JSON.stringify(body); }
    return fetch('/api/regress' + path, o).then(function (r) {
      return r.json().catch(function () { return {}; }).then(function (j) { if (!r.ok) throw new Error(j.error || ('HTTP ' + r.status)); return j; });
    });
  }
  function run(label, p) {
    busy(true); say(label + '…');
    return p.catch(function (e) { say(e.message, true); throw e; }).finally(function () { busy(false); });
  }
  function ignoreList() { return $('rgIgnore').value.split(',').map(function (s) { return s.trim(); }).filter(Boolean); }
  function fmtT(t) { try { return new Date(t).toLocaleString(); } catch (e) { return t || '—'; } }
  function curlFrom(r) {
    var q = function (s) { return "'" + String(s).replace(/'/g, "'\\''") + "'"; };
    var c = 'curl -X ' + r.method + ' ' + q(r.url);
    Object.keys(r.headers || {}).forEach(function (k) { c += ' -H ' + q(k + ': ' + r.headers[k]); });
    if (r.body) c += ' -d ' + q(r.body);
    return c;
  }

  /* ---------- preview ---------- */
  var pt;
  function parsePreview() {
    clearTimeout(pt);
    var v = $('rgCurl').value.trim(), box = $('rgPreview');
    if (!v) { st.preview = null; box.textContent = 'Parsed request preview appears here.'; buttons(); return; }
    pt = setTimeout(function () {
      api('POST', '/parse', { curl: v }).then(function (j) {
        st.preview = j; box.replaceChildren();
        var r = j.request, h = el('div');
        h.append(el('b', null, r.method), document.createTextNode(' ' + r.url), el('span', 'rg-chip ' + (j.approved ? 'ok' : 'no'), j.approved ? 'approved demo endpoint' : 'import only'));
        box.append(h);
        Object.keys(r.headers || {}).forEach(function (k) { box.append(el('div', null, k + ': ' + r.headers[k])); });
        if (r.body) box.append(el('div', null, 'body: ' + r.body));
        if (r.redacted && r.redacted.length) box.append(el('div', null, '🔒 redacted: ' + r.redacted.join(', ')));
        (r.warnings || []).forEach(function (w) { box.append(el('div', null, '⚠ ' + w)); });
        if (!j.approved) box.append(el('div', null, j.reason));
        buttons();
      }).catch(function (e) { st.preview = null; box.textContent = '✖ ' + e.message; buttons(); });
    }, 250);
  }

  function buttons() {
    var s = st.cur, ok = !!(st.preview && st.preview.approved), base = !!(s && s.baselineId), b = busyCount > 0;
    var last = s && s.snapshots.length ? s.snapshots[s.snapshots.length - 1] : null;
    $('rgCapture').disabled = b || !ok;
    $('rgFetch').disabled = b || !(ok && base && s);
    $('rgUpdate').disabled = b || !(s && last && last.id !== s.baselineId);
    $('rgReset').disabled = b || !base;
    $('rgDel').disabled = !s;
    $('rgImport').disabled = b || (!s && !$('rgCurl').value.trim());
    $('rgExport').disabled = !s;
    var m = s && s.monitor ? s.monitor.status : 'stopped';
    $('rgMStart').disabled = !(s && ok && base) || m === 'running';
    $('rgMPause').disabled = m !== 'running';
    $('rgMStop').disabled = m === 'stopped';
  }

  /* ---------- sessions ---------- */
  function refreshList(selectId) {
    return api('GET', '/sessions').then(function (l) {
      st.sessions = l; var sel = $('rgSession'); sel.replaceChildren();
      var o = el('option', null, l.length ? 'Select a session…' : 'No sessions yet'); o.value = ''; sel.append(o);
      l.forEach(function (s) { var op = el('option', null, s.name); op.value = s.id; sel.append(op); });
      sel.value = selectId || (st.cur ? st.cur.id : '');
    });
  }
  function setSession(s, keepForm) {
    st.cur = s; st.bodies = {};
    if (s && !keepForm) {
      $('rgName').value = s.name; $('rgCurl').value = curlFrom(s.request); $('rgIgnore').value = (s.ignore || []).join(', ');
      st.dirty = false; parsePreview();
    }
    if (s) $('rgSession').value = s.id;
    renderMonitor(); renderHistory(); buttons();
    clearTimeout(st.poll); if (s && s.monitor.status === 'running') schedulePoll();
  }
  function ensure() {
    if (st.cur) {
      if (!st.dirty && $('rgIgnore').value === (st.cur.ignore || []).join(', ') && $('rgName').value === st.cur.name) return Promise.resolve(st.cur);
      var body = { name: $('rgName').value, ignore: ignoreList() };
      if (st.dirty) body.curl = $('rgCurl').value;
      return api('PATCH', '/sessions/' + st.cur.id, body).then(function (s) { st.dirty = false; setSession(s, true); return refreshList().then(function () { return s; }); });
    }
    return api('POST', '/sessions', { name: $('rgName').value, curl: $('rgCurl').value, ignore: ignoreList() }).then(function (s) { setSession(s, true); $('rgName').value = s.name; return refreshList(s.id).then(function () { return s; }); });
  }

  /* ---------- actions ---------- */
  function capture() {
    if (st.cur && st.cur.baselineId && !confirm('Replace the existing baseline with a freshly captured response?')) return;
    run('Capturing baseline', ensure().then(function (s) { return api('POST', '/sessions/' + s.id + '/capture'); })).then(function (s) {
      setSession(s, true); st.cmp = null; renderCmp(); say('Baseline saved ' + fmtT(s.snapshots[s.snapshots.length - 1].createdAt) + '.');
    }).catch(function () {});
  }
  function fetchLatest() {
    run('Fetching latest', ensure().then(function (s) { return api('POST', '/sessions/' + s.id + '/fetch'); })).then(function (j) {
      setSession(j.session, true); st.cmp = j.comparison; renderCmp();
      say(j.comparison.identical ? 'No differences from the baseline.' : 'Differences detected.');
    }).catch(function () {});
  }
  function compareIds(a, b) {
    return run('Comparing', api('POST', '/sessions/' + st.cur.id + '/compare', { a: a || '', b: b || '' })).then(function (c) { st.cmp = c; renderCmp(); say('Comparison complete.'); }).catch(function () {});
  }
  function setBaseline(id, msg) {
    run('Updating baseline', api('POST', '/sessions/' + st.cur.id + '/baseline', { snapshotId: id })).then(function (s) {
      setSession(s, true); st.cmp = null; renderCmp(); say(msg);
    }).catch(function () {});
  }
  function importResp() {
    var role = $('rgRole').value, body = $('rgBody').value;
    if (!body.trim()) { say('Paste a response body first.', true); return; }
    run('Importing', ensure().then(function (s) {
      return api('POST', '/sessions/' + s.id + '/snapshots', { role: role, status: +$('rgStatusIn').value || 200, body: body, label: 'Imported' });
    })).then(function (s) {
      setSession(s, true); st.cmp = null;
      if (role === 'latest' && s.baselineId) return compareIds(s.baselineId, s.snapshots[s.snapshots.length - 1].id);
      renderCmp(); say('Imported as ' + role + '.');
    }).catch(function () {});
  }
  function monitor(action) {
    if (!st.cur) return;
    api('POST', '/sessions/' + st.cur.id + '/monitor', { action: action, intervalSec: +$('rgInt').value }).then(function (s) {
      setSession(s, true); say('Monitoring ' + s.monitor.status + '.');
    }).catch(function (e) { say(e.message, true); });
  }
  function schedulePoll() {
    st.poll = setTimeout(function () {
      if ($('regPanel').hidden || !st.cur) return;
      api('GET', '/sessions/' + st.cur.id).then(function (s) {
        var a = st.cur.checks, b = s.checks;
        var changed = b.length !== a.length || (b.length > 0 && a.length > 0 && b[b.length - 1].time !== a[a.length - 1].time);
        st.cur = s; renderMonitor(); renderHistory(); buttons();
        if (changed && s.baselineId && s.snapshots.length) api('POST', '/sessions/' + s.id + '/compare', { a: '', b: '' }).then(function (c) { st.cmp = c; renderCmp(); }).catch(function () {});
        if (s.monitor.status === 'running') schedulePoll();
      }).catch(function () {});
    }, 4000);
  }

  /* ---------- rendering ---------- */
  function renderMonitor() {
    var m = st.cur ? st.cur.monitor : null, box = $('rgMon'), s = m ? m.status : 'stopped';
    box.className = 'rg-mon ' + s;
    $('rgMonText').textContent = s === 'running' ? 'Monitoring every ' + m.intervalSec + 's' : s === 'paused' ? 'Monitoring paused' : 'Monitoring off';
    $('rgMInfo').textContent = m ? 'Last check: ' + (m.lastCheck ? fmtT(m.lastCheck) : '—') + ' · last success: ' + (m.lastSuccess ? fmtT(m.lastSuccess) : '—') + (m.lastError ? ' · ' + m.lastError : '') : 'Last check: —';
  }
  function setStat(id, v) { $(id).textContent = v; }
  function renderCmp() {
    var c = st.cmp, out = $('rgOut'); $('rgJson').disabled = $('rgMd').disabled = !c;
    $('rgNote').textContent = c && c.note ? c.note : '';
    if (!c) { ['rgAdd', 'rgRem', 'rgMod', 'rgTyp', 'rgSim', 'rgSt', 'rgSz', 'rgTm'].forEach(function (i) { setStat(i, '—'); }); out.replaceChildren(el('div', 'empty', 'Capture a baseline, then fetch the latest response to see differences.')); return; }
    setStat('rgAdd', c.counts.added); setStat('rgRem', c.counts.removed); setStat('rgMod', c.counts.modified); setStat('rgTyp', c.counts.typeChanged);
    setStat('rgSim', c.similarity + '%');
    setStat('rgSt', c.statusOld === c.statusNew ? String(c.statusNew) : c.statusOld + ' → ' + c.statusNew);
    var d = c.sizeNew - c.sizeOld; setStat('rgSz', (d > 0 ? '+' : '') + d + ' B');
    var t = c.timeNew - c.timeOld; setStat('rgTm', (t > 0 ? '+' : '') + t.toFixed(2) + ' ms');
    document.querySelectorAll('#regPanel .stat').forEach(function (x) { x.classList.remove('reveal'); void x.offsetWidth; x.classList.add('reveal'); });
    if (st.tab === 'diff') renderDiff(out); else if (st.tab === 'fields') renderFields(out); else if (st.tab === 'headers') renderHeaders(out); else renderTree(out);
  }
  function renderDiff(out) {
    out.replaceChildren(); var i = 0, j = 0, uni = $('rgView').value === 'unified', only = $('rgOnly').checked;
    st.cmp.lines.forEach(function (x) {
      var o = x.type !== 'added' ? ++i : '', n = x.type !== 'deleted' ? ++j : '';
      if (only && x.type === 'unchanged') return;
      var r = el('div', 'diffrow');
      if (uni) { r.style.gridTemplateColumns = '1fr'; r.append(cell([o, n].filter(Boolean).join(' / '), (x.type === 'added' ? '+ ' : x.type === 'deleted' ? '- ' : '  ') + x.text, x.type)); }
      else r.append(cell(o, o !== '' ? x.text : '', x.type === 'deleted' ? 'deleted' : ''), cell(n, n !== '' ? x.text : '', x.type === 'added' ? 'added' : ''));
      out.append(r);
    });
    if (!out.children.length) out.append(el('div', 'empty', st.cmp.identical ? 'Responses are identical (ignored fields excluded).' : 'No lines to display.'));
  }
  function show(v) { return v === undefined ? '' : JSON.stringify(v); }
  function renderFields(out) {
    out.replaceChildren(); var f = st.cmp.fields;
    if (!f.length) { out.append(el('div', 'empty', 'No field differences.')); return; }
    var t = el('table', 'rg-table'), h = el('tr'); ['Path', 'Change', 'Baseline', 'Latest'].forEach(function (x) { h.append(el('th', null, x)); }); t.append(h);
    f.forEach(function (x) {
      var r = el('tr'), p = el('td'), k = el('td');
      p.append(el('code', null, x.path)); k.append(el('span', 'rg-kind ' + x.kind, x.kind.replace('_', ' ')));
      r.append(p, k, el('td', null, x.kind === 'added' ? '—' : show(x.old)), el('td', null, x.kind === 'removed' ? '—' : (x.kind === 'added' && x['new'] === undefined ? 'null' : show(x['new'])))); t.append(r);
    });
    out.append(t);
  }
  function renderHeaders(out) {
    out.replaceChildren(); var h = st.cmp.headers;
    if (!h.length) { out.append(el('div', 'empty', 'No header differences (volatile headers such as Date are ignored).')); return; }
    var t = el('table', 'rg-table'), r0 = el('tr'); ['Header', 'Change', 'Baseline', 'Latest'].forEach(function (x) { r0.append(el('th', null, x)); }); t.append(r0);
    h.forEach(function (x) { var r = el('tr'), k = el('td'); k.append(el('span', 'rg-kind ' + x.kind, x.kind)); r.append(el('td', null, x.name), k, el('td', null, x.old || '—'), el('td', null, x['new'] || '—')); t.append(r); });
    out.append(t);
  }
  function snapBody(id) {
    if (st.bodies[id]) return Promise.resolve(st.bodies[id]);
    return api('GET', '/sessions/' + st.cur.id + '/snapshots/' + id).then(function (s) { st.bodies[id] = s; return s; });
  }
  function renderTree(out) {
    out.replaceChildren(el('div', 'empty', 'Loading…'));
    var c = st.cmp, kinds = {}, anc = {};
    c.fields.forEach(function (f) {
      kinds[f.path] = f.kind; var p = f.path, i;
      while ((i = Math.max(p.lastIndexOf('.'), p.lastIndexOf('['))) > 0) { p = p.slice(0, i); anc[p] = 1; }
    });
    anc['$'] = 1;
    Promise.all([snapBody(c.a), snapBody(c.b)]).then(function (r) {
      var wrap = el('div', 'rg-tree');
      [[r[0], 'a'], [r[1], 'b']].forEach(function (p) {
        var col = el('div'), v;
        try { v = JSON.parse(p[0].body); } catch (e) { col.textContent = p[0].body; wrap.append(col); return; }
        col.append(node(null, v, '$', p[1], kinds, anc, 0)); wrap.append(col);
      });
      out.replaceChildren(wrap);
    }).catch(function (e) { out.replaceChildren(el('div', 'empty', e.message)); });
  }
  function cls(path, side, kinds) {
    var k = kinds[path]; if (!k) return '';
    if (k === 'added') return side === 'b' ? 'added' : '';
    if (k === 'removed') return side === 'a' ? 'deleted' : '';
    return 'modified';
  }
  function node(key, v, path, side, kinds, anc, depth) {
    var isObj = v !== null && typeof v === 'object', label = key === null ? '' : key + ': ';
    if (!isObj) { var l = el('div', 'lf ' + cls(path, side, kinds)); if (key !== null) l.append(el('span', 'k', label)); l.append(document.createTextNode(JSON.stringify(v))); return l; }
    var arr = Array.isArray(v), keys = Object.keys(v), d = el('details', anc[path] && path !== '$' ? 'hasch' : ''), s = el('summary', cls(path, side, kinds));
    d.open = depth < 2 || !!anc[path];
    if (key !== null) s.append(el('span', 'k', label));
    s.append(document.createTextNode((arr ? '[' : '{') + keys.length + (arr ? ' items]' : ' keys}'))); d.append(s);
    keys.forEach(function (k) { d.append(node(arr ? '' : k, v[k], arr ? path + '[' + k + ']' : path + '.' + k, side, kinds, anc, depth + 1)); });
    return d;
  }
  function renderHistory() {
    var ul = $('rgHist'), s = st.cur; ul.replaceChildren();
    var ea = $('rgA'), eb = $('rgB'), pa = ea.value, pb = eb.value; ea.replaceChildren(); eb.replaceChildren();
    if (!s || !s.snapshots.length) { var e0 = el('li'); e0.append(el('small', null, 'No snapshots yet.')); ul.append(e0); return; }
    s.snapshots.forEach(function (sn, i) {
      var t = (i + 1) + '. ' + sn.label + ' · ' + fmtT(sn.createdAt);
      [ea, eb].forEach(function (sel) { var o = el('option', null, t); o.value = sn.id; sel.append(o); });
    });
    var has = function (id) { return s.snapshots.some(function (x) { return x.id === id; }); };
    ea.value = pa && has(pa) ? pa : (s.baselineId || s.snapshots[0].id);
    eb.value = pb && has(pb) ? pb : s.snapshots[s.snapshots.length - 1].id;
    var items = [];
    s.snapshots.forEach(function (sn) { items.push({ t: sn.createdAt, sn: sn }); });
    (s.checks || []).forEach(function (c) { items.push({ t: c.time, ck: c }); });
    items.sort(function (x, y) { return x.t < y.t ? 1 : -1; });
    items.slice(0, 60).forEach(function (it) {
      if (it.sn) {
        var sn = it.sn, li = el('li', sn.id === s.baselineId ? 'base' : '');
        li.append(el('strong', null, sn.label + (sn.id === s.baselineId ? ' (baseline)' : '')), el('small', null, fmtT(sn.createdAt) + ' · ' + sn.source + ' · HTTP ' + sn.status + ' · ' + sn.size + ' B · ' + sn.durationMs.toFixed(2) + ' ms'));
        if (sn.id !== s.baselineId) { var b = el('button', null, 'Restore as baseline'); b.onclick = function () { if (confirm('Replace the baseline with this snapshot?')) setBaseline(sn.id, 'Baseline restored.'); }; li.append(b); }
        ul.append(li);
      } else {
        var c = it.ck, l2 = el('li', c.error ? 'err' : c.changed ? 'chg' : '');
        l2.append(el('strong', null, c.error ? 'Check failed' : c.changed ? 'Changes detected' : 'No changes'), el('small', null, fmtT(c.time) + ' · ' + c.source + (c.error ? ' · ' + c.error : ' · +' + c.counts.added + ' −' + c.counts.removed + ' ~' + (c.counts.modified + c.counts.typeChanged) + ' · ' + c.similarity + '% similar')));
        ul.append(l2);
      }
    });
  }

  /* ---------- reports ---------- */
  function download(name, type, text) {
    var u = URL.createObjectURL(new Blob([text], { type: type })), a = document.createElement('a'); a.href = u; a.download = name; a.click(); setTimeout(function () { URL.revokeObjectURL(u); }, 1000);
  }
  function report() { return { generatedAt: new Date().toISOString(), session: st.cur ? st.cur.name : '', request: st.cur ? st.cur.request : null, ignore: st.cur ? st.cur.ignore : [], comparison: st.cmp }; }
  function md() {
    var c = st.cmp, L = ['# API regression report', '', '**Session:** ' + (st.cur ? st.cur.name : ''), '**Generated:** ' + new Date().toISOString(), '',
      '| Metric | Value |', '| --- | --- |', '| Added | ' + c.counts.added + ' |', '| Removed | ' + c.counts.removed + ' |', '| Modified | ' + c.counts.modified + ' |', '| Type changes | ' + c.counts.typeChanged + ' |',
      '| Similarity | ' + c.similarity + '% |', '| Status | ' + c.statusOld + ' → ' + c.statusNew + ' |', '| Size | ' + c.sizeOld + ' → ' + c.sizeNew + ' B |', '| Time | ' + c.timeOld.toFixed(2) + ' → ' + c.timeNew.toFixed(2) + ' ms |', '', '## Field changes', ''];
    if (!c.fields.length) L.push('_None_');
    c.fields.forEach(function (f) { L.push('- `' + f.path + '` **' + f.kind + '**' + (f.kind === 'added' ? ' → ' + show(f['new']) : f.kind === 'removed' ? ' (was ' + show(f.old) + ')' : ': ' + show(f.old) + ' → ' + show(f['new']))); });
    L.push('', '## Header changes', ''); if (!c.headers.length) L.push('_None_');
    c.headers.forEach(function (h) { L.push('- `' + h.name + '` ' + h.kind + ': ' + (h.old || '—') + ' → ' + (h['new'] || '—')); });
    return L.join('\n');
  }

  /* ---------- wiring ---------- */
  function enter() {
    document.body.classList.add('regmode'); $('regPanel').hidden = false;
    document.querySelectorAll('.nav').forEach(function (n) { n.classList.toggle('active', n === $('regNav')); });
    $('crumb').textContent = 'API regression';
    refreshList().then(function () { if (st.cur && st.cur.monitor.status === 'running') schedulePoll(); });
  }
  function leave() { document.body.classList.remove('regmode'); $('regPanel').hidden = true; $('regNav').classList.remove('active'); }
  $('regNav').onclick = enter;
  document.querySelectorAll('[data-format]').forEach(function (n) { n.addEventListener('click', leave); });
  $('apiNav').addEventListener('click', leave);

  $('rgCurl').oninput = function () { st.dirty = true; parsePreview(); buttons(); };
  $('rgName').oninput = $('rgIgnore').oninput = buttons;
  $('rgDemo').onclick = function () { $('rgCurl').value = "curl -s '" + location.origin + "/api/demo/live'"; if (!$('rgName').value) $('rgName').value = 'Demo inventory API'; st.dirty = true; parsePreview(); };
  $('rgNew').onclick = function () { clearTimeout(st.poll); st.cur = null; $('rgSession').value = ''; $('rgName').value = ''; $('rgCurl').value = ''; st.cmp = null; st.preview = null; $('rgPreview').textContent = 'Parsed request preview appears here.'; renderMonitor(); renderHistory(); renderCmp(); buttons(); say('Ready.'); };
  $('rgSession').onchange = function (e) {
    if (!e.target.value) return;
    api('GET', '/sessions/' + e.target.value).then(function (s) {
      setSession(s); st.cmp = null; renderCmp();
      if (s.baselineId && s.snapshots.length > 1) compareIds('', '');
    }).catch(function (x) { say(x.message, true); });
  };
  $('rgDel').onclick = function () {
    if (!st.cur || !confirm('Delete this session and all its snapshots?')) return;
    api('DELETE', '/sessions/' + st.cur.id).then(function () { $('rgNew').onclick(); return refreshList(); }).catch(function (e) { say(e.message, true); });
  };
  $('rgCapture').onclick = capture;
  $('rgFetch').onclick = fetchLatest;
  $('rgUpdate').onclick = function () { var s = st.cur; if (s && confirm('Use the latest snapshot as the new baseline?')) setBaseline(s.snapshots[s.snapshots.length - 1].id, 'Baseline updated to the latest snapshot.'); };
  $('rgReset').onclick = function () { if (confirm('Reset the baseline? History is kept.')) setBaseline('', 'Baseline reset. Capture or import a new one.'); };
  $('rgImport').onclick = importResp;
  $('rgMStart').onclick = function () { monitor('start'); };
  $('rgMPause').onclick = function () { monitor('pause'); };
  $('rgMStop').onclick = function () { monitor('stop'); };
  $('rgCmp').onclick = function () { if (st.cur) compareIds($('rgA').value, $('rgB').value); };
  $('rgOnly').onchange = $('rgView').onchange = renderCmp;
  document.querySelectorAll('.rg-tabs button').forEach(function (b) {
    b.onclick = function () { st.tab = b.dataset.t; document.querySelectorAll('.rg-tabs button').forEach(function (x) { x.classList.toggle('on', x === b); }); if (st.cmp) renderCmp(); };
  });
  $('rgJson').onclick = function () { download('godiff-regression-report.json', 'application/json', JSON.stringify(report(), null, 2)); };
  $('rgMd').onclick = function () { download('godiff-regression-report.md', 'text/markdown', md()); };
  $('rgExport').onclick = function () {
    api('GET', '/sessions/' + st.cur.id + '/export').then(function (e) { download('godiff-session-' + st.cur.name.replace(/[^\w-]+/g, '_') + '.json', 'application/json', JSON.stringify(e, null, 2)); }).catch(function (e) { say(e.message, true); });
  };
  $('rgFile').onchange = function (e) {
    var f = e.target.files[0]; e.target.value = ''; if (!f) return;
    if (f.size > 3e6) { say('Session file exceeds 3 MB.', true); return; }
    f.text().then(function (t) { return run('Importing session', api('POST', '/import', JSON.parse(t))); }).then(function (s) { return refreshList(s.id).then(function () { setSession(s); st.cmp = null; renderCmp(); say('Session imported.'); }); }).catch(function (x) { say(x.message || 'Invalid session file.', true); });
  };
  buttons();
})();
