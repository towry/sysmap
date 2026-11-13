import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

const html = readFileSync(new URL('./template.html', import.meta.url), 'utf8');
const script = (id) => {
  const match = html.match(new RegExp(`<script id="${id}">([\\s\\S]*?)</script>`));
  assert.ok(match, `missing production script ${id}`);
  return match[1];
};
function runtime(locale = 'en-US', extra = {}) {
  const context = vm.createContext({navigator: {language: locale}, ...extra});
  vm.runInContext(script('viewer-language') + script('viewer-pure'), context, {timeout: 1000});
  const api = vm.runInContext('({createViewer, t, viewerEscape, LANG})', context);
  return {context, api, view: (data, state) => api.createViewer(data, state, api.t, api.viewerEscape)};
}
const plain = (value) => JSON.parse(JSON.stringify(value));
const node = (id, extra = {}) => ({id, title: id, kind: 'biz', parent: '', children: [], desc: '', detail: [], refs: [], ...extra});
const hop = (id, role = 'node') => ({id, role});
const edge = (from, to, async = false, extra = {}) => ({from, to, async, label: '', ...extra});
function model(nodes, edges = [], items = [], flows = []) {
  return {title: '', desc: '', nodes, edges, flows, diags: [], fileVersions: [], impact: {
    items, affected: [], level: 'contained', summary: {
      wired: [], inspect: [], changedCore: [], newCore: [], changedBiz: [], changedExt: [], newOther: [], removed: [], reused: []
    }
  }};
}
const item = (id, extra = {}) => ({id, mark: '~', dependents: [], wired: [], paths: {}, reasons: {}, reusesCore: [], dependsBiz: [], dependsExt: [], flows: [], notes: [], ...extra});

test('all production script blocks parse, including the complete browser controller', () => {
  for (const [i, match] of [...html.matchAll(/<script([^>]*)>([\s\S]*?)<\/script>/g)].entries()) {
    if (!match[1].includes('application/json')) assert.doesNotThrow(() => new vm.Script(match[2], {filename: `template-script-${i}.js`}));
  }
});

test('backend wired decisions are authoritative for additions and removals, not path lengths', () => {
  const {view} = runtime();
  const v = view(model([node('new'), node('caller'), node('via')]), {});
  const removed = item('new', {mark: '-', dependents: ['caller'], wired: ['caller'], paths: {caller: ['caller', 'via', 'new']}});
  assert.equal(v.wiredCount(removed), 1);
  const added = item('new', {mark: '+', dependents: ['caller'], wired: [], paths: {caller: ['caller', 'new']}});
  assert.equal(v.wiredCount(added), 0);
});

test('impact draws actual synchronous writer and outgoing async subscriber evidence, deduplicated', () => {
  const write = edge('writer', 'store', false, {label: 'writes'});
  const read = edge('reader', 'store', false, {label: 'reads'});
  const publish = edge('store', 'subscriber', true, {label: 'updated'});
  const change = item('writer', {dependents: ['reader', 'subscriber'], reasons: {
    reader: {hops: [hop('reader'), hop('store', 'store'), hop('writer')], edges: [read, write], graph: 'after'},
    subscriber: {hops: [hop('subscriber'), hop('store', 'store'), hop('writer')], edges: [publish, write], graph: 'after'}
  }});
  // These decoys must not decide direction, labels or transport in the impact view.
  const data = model(['writer', 'store', 'reader', 'subscriber'].map((id) => node(id)), [edge('store', 'writer', true)], [change]);
  const v = runtime().view(data, {impact: '*'}).impactView();
  assert.deepEqual(new Set(v.ids), new Set(['writer', 'store', 'reader', 'subscriber']));
  assert.deepEqual(plain(v.edges.map((e) => [e.a, e.b, e.async, e.labels[0]])), [
    ['reader', 'store', false, 'reads'], ['writer', 'store', false, 'writes'], ['store', 'subscriber', true, 'updated']
  ]);
  assert.equal(v.edges.find((e) => e.a === 'writer').count, 1);
});

test('impact filtering and typed container hops do not invent containment edges', () => {
  const change = item('leaf', {reasons: {caller: {
    hops: [hop('caller'), hop('box', 'container'), hop('leaf')], edges: [edge('caller', 'box')], graph: 'before'
  }}});
  const other = item('other');
  const data = model([node('box', {children: ['leaf']}), node('leaf', {parent: 'box'}), node('caller'), node('other')], [], [change, other]);
  const v = runtime().view(data, {impact: 'leaf'}).impactView();
  assert.deepEqual(plain(v.edges.map((e) => [e.a, e.b])), [['caller', 'box']]);
  assert.ok(!v.ids.includes('other'));
});

test('pathTree uses typed roles even when hierarchy and edge heuristics disagree; escapes model text', () => {
  const data = model([node('root', {title: '<Root>'}), node('box'), node('store'), node('reader', {title: '读者 & <x>'})], [edge('root', 'box', true)]);
  const change = item('root', {mark: '-', wired: ['reader'], paths: {reader: ['reader', 'root']}, reasons: {
    reader: {hops: [hop('reader'), hop('store', 'store'), hop('box', 'container'), hop('root')], edges: [], graph: 'before'}
  }});
  const v = runtime().view(data, {});
  const tree = v.pathTree(change);
  assert.match(tree, /Via container/);
  assert.match(tree, /Via shared store/);
  assert.match(tree, /Must change/);
  assert.match(tree, /Removed/);
  assert.match(tree, /&lt;Root&gt;/);
  assert.match(tree, /读者 &amp; &lt;x&gt;/);
  assert.doesNotMatch(tree, /<x>/);
  assert.equal(v.pathTree(item('root')), '');
});

test('flow transport is the resolved step value, with unknown transport visibly distinct', () => {
  const steps = [
    {from: 'a', to: 'b', async: true, note: 'queue'},
    {from: 'b', to: 'c', async: false, note: 'read'},
    {from: 'c', to: 'd', unresolved: true, note: 'missing'}
  ];
  const data = model(['a', 'b', 'c', 'd'].map((id) => node(id)), [edge('a', 'b'), edge('b', 'c', true), edge('c', 'd')], [], [{id: 'flow', steps}]);
  const v = runtime().view(data, {flow: 'flow'});
  const result = v.flowView();
  assert.deepEqual(plain(result.edges.map((e) => [e.async, e.unknown])), [[true, false], [false, false], [false, true]]);
  assert.deepEqual(plain(steps.map(v.transport)), ['~>', '→', '?']);
  assert.deepEqual(plain(result.edges.map(v.edgeTransport)), [
    {dash: '7 5', label: ''}, {dash: '', label: ''}, {dash: '2 5', label: '?'}
  ]);
  assert.equal(v.transport({}), '?');
  assert.equal(runtime().view(data, {flow: 'absent'}).flowView().edges.length, 0);
});

test('repeated flow pairs retain mixed transport and unresolved counts without fallback labels', () => {
  const steps = [{from: 'a', to: 'b', async: true, note: 'first'}, {from: 'a', to: 'b', async: false}, {from: 'a', to: 'b', unresolved: true}];
  const v = runtime().view(model([node('a'), node('b')], [edge('a', 'b', true, {label: 'not a step note'})], [], [{id: 'f', steps}]), {flow: 'f'});
  const e = v.flowView().edges[0];
  assert.equal(e.count, 3);
  assert.deepEqual(plain(e.transports), {sync: 1, async: 1, unknown: 1});
  assert.deepEqual(plain(e.labels), ['first']);
  assert.equal(v.edgeTransport(e).label, '→×1 / ~>×1 / ?×1');
});

test('flow plan styles use backend candidate mark counts, not frontend graph marks', () => {
  for (const [markCounts, marks, plan] of [
    [{unchanged: 0, added: 3, removed: 0}, {'': 0, '+': 3, '-': 0}, {cls: 'new', label: '+3'}],
    [{unchanged: 0, added: 0, removed: 2}, {'': 0, '+': 0, '-': 2}, {cls: 'del', label: '-2'}],
    [{unchanged: 2, added: 3, removed: 1}, {'': 2, '+': 3, '-': 1}, {cls: 'mixed', label: '=2 · +3 · -1'}],
    [{unchanged: 4, added: 0, removed: 0}, {'': 4, '+': 0, '-': 0}, {cls: '', label: ''}],
    [{unchanged: 0, added: 0, removed: 0}, {'': 0, '+': 0, '-': 0}, {cls: '', label: ''}]
  ]) {
    const unresolved = Object.values(markCounts).every((n) => n === 0);
    const step = {from: 'a', to: 'b', markCounts, ...(unresolved ? {unresolved: true} : {async: false})};
    const data = model([node('a'), node('b')], [edge('a', 'b', true, {mark: '-'})], [], [{id: 'f', steps: [step]}]);
    const v = runtime().view(data, {flow: 'f'});
    const e = v.flowView().edges[0];
    assert.deepEqual(plain(e.marks), marks);
    assert.deepEqual(plain(v.edgePlan(e)), plan);
    assert.equal(e.unknown, unresolved);
    assert.equal(v.edgeTransport(e).dash, unresolved ? '2 5' : '');
  }
});

test('repeated flow steps sum candidate instances while transport still counts steps', () => {
  const matched = {from: 'a', to: 'b', async: true, note: 'match', markCounts: {unchanged: 2, added: 3, removed: 1}};
  const missing = {from: 'a', to: 'b', unresolved: true, markCounts: {unchanged: 0, added: 0, removed: 0}};
  const data = model([node('a'), node('b')], [], [], [{id: 'f', steps: [matched, matched, missing, missing]}]);
  const v = runtime().view(data, {flow: 'f'});
  const result = v.flowView();
  assert.equal(result.edges.length, 1);
  const e = result.edges[0];
  assert.deepEqual(plain(e.marks), {'': 4, '+': 6, '-': 2});
  assert.deepEqual(plain(v.edgePlan(e)), {cls: 'mixed', label: '=4 · +6 · -2'});
  assert.equal(e.count, 4);
  assert.deepEqual(plain(e.transports), {sync: 0, async: 2, unknown: 2});
  assert.deepEqual(plain(v.edgeTransport(e)), {dash: '2 5', label: '~>×2 / ?×2'});
  assert.deepEqual(plain(e.labels), ['match', 'match']);
});

test('plan styling distinguishes node removal, added and removed edges, and mixed unchanged aggregates', () => {
  const data = model([node('a'), node('b')], [edge('a', 'b'), edge('a', 'b', true, {mark: '+'}), edge('a', 'b', false, {mark: '-'})]);
  const v = runtime().view(data, {hood: 'a', hops: 1});
  assert.deepEqual(plain(['', '+', '~', '-'].map(v.nodePlan)), [
    {cls: '', text: ''}, {cls: 'new', text: 'Added'}, {cls: 'chg', text: 'Changed'}, {cls: 'del', text: 'Removed'}
  ]);
  const e = v.hoodView().edges[0];
  assert.deepEqual(plain(e.marks), {'': 1, '+': 1, '-': 1});
  assert.deepEqual(plain(v.edgePlan(e)), {cls: 'mixed', label: '=1 · +1 · -1'});
  for (const [mark, cls, label] of [['+', 'new', '+1'], ['-', 'del', '-1'], ['', '', '']]) {
    const one = runtime().view(model(data.nodes, [edge('a', 'b', false, {mark})]), {hood: 'a', hops: 1});
    assert.deepEqual(plain(one.edgePlan(one.hoodView().edges[0])), {cls, label});
  }
  for (const cls of ['m-new', 'm-chg', 'm-del', 'plan-new', 'plan-del', 'plan-mixed']) assert.ok(html.includes(`.${cls}`), `missing visible style ${cls}`);
});

test('impact preserves mixed marks across before/after evidence and unchanged edges', () => {
  const reasons = {};
  for (const [id, mark, graph] of [['first', '', 'before'], ['second', '+', 'after'], ['third', '-', 'before']]) {
    reasons[id] = {hops: [hop('b'), hop('a')], edges: [edge('b', 'a', false, {mark})], graph};
  }
  const v = runtime().view(model([node('a'), node('b')], [], [item('a', {reasons})]), {impact: '*'});
  const e = v.impactView().edges[0];
  assert.equal(e.count, 3);
  assert.equal(v.edgePlan(e).label, '=1 · +1 · -1');
});

test('hood layout keeps the most specific neighbour independent of input edge order', () => {
  const nodes = [node('hub'), node('box', {children: ['leaf']}), node('leaf', {parent: 'box'})];
  for (const edges of [[edge('hub', 'box'), edge('hub', 'leaf')], [edge('hub', 'leaf'), edge('hub', 'box')]]) {
    const result = runtime().view(model(nodes, edges), {hood: 'hub', hops: 1}).hoodView();
    assert.deepEqual(plain(result.ids), ['hub', 'leaf']);
    assert.equal(result.edges[0].count, 2);
  }
});

test('join neighbourhoods retain the backend-supplied multi-source chains', () => {
  const nodes = ['join', 'one', 'two', 'store'].map((id) => node(id));
  nodes[0].storeJoin = {stores: [{store: 'store', chain: ['one', 'store']}, {store: 'two', chain: ['two']}]};
  const result = runtime().view(model(nodes, [edge('one', 'store', true), edge('join', 'store')]), {hood: 'join', hops: 2}).hoodView();
  assert.deepEqual(new Set(result.ids), new Set(['join', 'one', 'store', 'two']));
  assert.equal(result.edges.length, 2);
});

test('language selection, complete catalogs and interpolation preserve model strings', () => {
  for (const [locale, word] of [['en-US', 'Removed'], ['fr-FR', 'Removed'], ['zh-CN', '移除'], ['zh-TW', '移除']]) {
    const {api, context} = runtime(locale);
    assert.equal(api.t('removed'), word);
    const title = '业务 {unchanged} & <fictional>';
    assert.ok(api.t('impactTitle', {title}).includes(title));
    assert.deepEqual(Object.keys(api.LANG.en), Object.keys(api.LANG.zh));
    for (const [key, text] of Object.entries(api.LANG.en)) {
      assert.ok(text, key);
      if (!['languageButton', 'languageSwitch'].includes(key)) assert.doesNotMatch(text, /[\u3400-\u9fff]/, `untranslated English: ${key}`);
    }
    vm.runInContext('language = language === "en" ? "zh" : "en"', context);
    assert.notEqual(api.t('removed'), word);
  }
  const {api} = runtime();
  for (const match of html.matchAll(/data-(?:text|label|title)="(\w+)"/g)) assert.ok(api.LANG.en[match[1]], `missing static control copy: ${match[1]}`);
  for (const match of html.matchAll(/\bt\("(\w+)"/g)) assert.ok(api.LANG.en[match[1]], `missing generated copy: ${match[1]}`);
});

// Exercise the actual detail/head/sidebar renderers without a browser or a parallel renderer.
// These element sinks only capture generated strings; layout/DOM interaction needs browser checks.
function renderRuntime(extra = {}) {
  const elements = new Map();
  const get = (id) => {
    if (!elements.has(id)) elements.set(id, {innerHTML: '', textContent: '', hidden: false, attrs: {}, style: {setProperty() {}}, clientWidth: 960, clientHeight: 640,
      getBoundingClientRect: () => ({width: 0, height: 0}),
      classList: {contains: () => false, toggle() {}, add() {}, remove() {}},
      setAttribute(key, value) { this.attrs[key] = value; }, querySelectorAll: () => [], querySelector: () => null});
    return elements.get(id);
  };
  const r = runtime('en', {innerWidth: 1200, document: {getElementById: get, querySelectorAll: () => [], body: {dataset: {}}, documentElement: {dataset: {}}}, ...extra});
  const main = [...html.matchAll(/<script[^>]*>([\s\S]*?)<\/script>/g)].at(-1)[1];
  vm.runInContext(main.slice(0, main.indexOf('// Moving to another level or flow')), r.context);
  vm.runInContext('let enterAnim = null; pz = {zoom() {}, pan() {}, getScale: () => 1, getPan: () => ({x: 0, y: 0})}', r.context);
  vm.runInContext(main.slice(main.indexOf('function searchChrome()'), main.indexOf('document.addEventListener("click"')), r.context);
  return {...r, get, load(data, state) { r.context.input = data; r.context.selection = {scope: '', sel: '', flow: '', hood: '', impact: '', hops: 2, ...state}; vm.runInContext('state = selection; setData(input)', r.context); }};
}

test('generated overview, node detail, causes and flow panel translate; model data does not', () => {
  const r = renderRuntime();
  const change = item('writer', {mark: '-', wired: ['reader'], dependents: ['reader'], reasons: {
    reader: {hops: [hop('reader'), hop('writer')], edges: [edge('reader', 'writer', false, {label: '标签 <raw>'})], graph: 'before'}
  }});
  const data = model([node('writer', {title: '写入者', mark: '-', detail: ['说明 <raw>'], refs: ['fictional.go#Save']}), node('reader', {title: '读者'})], [], [change], [{id: 'f', title: '流程原文', desc: '描述原文', steps: [{from: 'writer', to: 'reader', unresolved: true, note: '备注原文'}]}]);
  data.impact.summary.wired = ['reader'];
  r.load(data, {});
  vm.runInContext('renderDetail(); renderSide()', r.context);
  assert.match(r.get('detail').innerHTML, /Overview/);
  assert.match(r.get('detail').innerHTML, /Removed/);
  assert.match(r.get('impactList').innerHTML, /Must change/);
  r.load(data, {sel: 'writer'});
  vm.runInContext('renderDetail()', r.context);
  assert.match(r.get('detail').innerHTML, /Details/);
  assert.match(r.get('detail').innerHTML, /说明 &lt;raw&gt;/);
  assert.match(r.get('detail').innerHTML, /fictional.go#Save/);
  r.load(data, {sel: 'reader'});
  vm.runInContext('renderDetail()', r.context);
  assert.match(r.get('detail').innerHTML, /Why must this change/);
  assert.match(r.get('detail').innerHTML, /Before plan/);
  assert.match(r.get('detail').innerHTML, /标签 &lt;raw&gt;/);
  r.load(data, {flow: 'f'});
  vm.runInContext('renderDetail(); renderPageHead()', r.context);
  assert.match(r.get('detail').innerHTML, /写入者 \? 读者/);
  assert.match(r.get('detail').innerHTML, /备注原文/);
  assert.match(r.get('detail').innerHTML, /Exit flow view/);
  assert.equal(r.get('scopeTitle').textContent, '流程原文');
  assert.equal(r.get('lead').textContent, '描述原文');
  vm.runInContext('language = "zh"; renderDetail(); renderPageHead()', r.context);
  assert.match(r.get('detail').innerHTML, /退出流程视图/);
  assert.equal(r.get('scopeTitle').textContent, '流程原文');
  assert.equal(r.get('lead').textContent, '描述原文');
});

test('flow detail and references are visible, escaped and unchanged across languages', () => {
  const r = renderRuntime();
  const data = model([node('a'), node('b')], [], [], [{
    id: 'f', title: '流程原文', desc: '描述原文',
    detail: ['流程说明 <img src=x onerror="alert(1)"> & 原文', '  second line'],
    refs: ['fictional/flow.go#Run<svg onload="alert(1)">', 'fictional/flow.mmd'],
    steps: [{from: 'a', to: 'b', async: false, note: '步骤原文'}]
  }]);
  r.load(data, {flow: 'f'});
  for (const language of ['en', 'zh']) {
    vm.runInContext(`language = "${language}"; renderDetail()`, r.context);
    const panel = r.get('detail').innerHTML;
    assert.ok(panel.includes(language === 'en' ? '<h3>Details</h3>' : '<h3>详细说明</h3>'));
    assert.ok(panel.includes(language === 'en' ? '<h3>Code references</h3>' : '<h3>代码位置</h3>'));
    assert.ok(panel.includes('流程说明 &lt;img src=x onerror=&quot;alert(1)&quot;&gt; &amp; 原文\n  second line'));
    assert.ok(panel.includes('<code>fictional/flow.go#Run&lt;svg onload=&quot;alert(1)&quot;&gt;</code>'));
    assert.ok(panel.includes('<code>fictional/flow.mmd</code>'));
    assert.match(panel, /步骤原文/);
    assert.doesNotMatch(panel, /<img|<svg|<script/);
  }
});

test('outgoing and incoming dependency panels retain each edge detail and reference safely', () => {
  const r = renderRuntime();
  const data = model([node('box', {children: ['a']}), node('a', {parent: 'box'}), node('b')], [
    edge('a', 'b', false, {label: '第一条 <label>', detail: ['边说明 <img src=x onerror="alert(1)"> & 原文', '  next line'], refs: ['fictional/edge.go#Call<svg onload="alert(1)">', 'fictional/edge.mmd']}),
    edge('a', 'b', true, {label: '第二条', detail: ['独立的异步边说明'], refs: ['fictional/queue.go#Send']}),
    edge('a', 'b')
  ]);
  for (const sel of ['a', 'box', 'b']) {
    r.load(data, {sel});
    for (const language of ['en', 'zh']) {
      vm.runInContext(`language = "${language}"; renderDetail()`, r.context);
      const panel = r.get('detail').innerHTML;
      const heading = sel === 'b' ? (language === 'en' ? 'Dependents' : '被依赖') : (language === 'en' ? 'Dependencies' : '依赖');
      assert.ok(panel.includes(`<h3>${heading} <span>1</span></h3>`));
      assert.match(panel, /第一条 &lt;label&gt;/);
      assert.ok(panel.includes('边说明 &lt;img src=x onerror=&quot;alert(1)&quot;&gt; &amp; 原文\n  next line'));
      assert.ok(panel.includes('<code>fictional/edge.go#Call&lt;svg onload=&quot;alert(1)&quot;&gt;</code>'));
      assert.ok(panel.includes('<code>fictional/edge.mmd</code>'));
      assert.match(panel, /独立的异步边说明/);
      assert.ok(panel.includes('<code>fictional/queue.go#Send</code>'));
      assert.ok(panel.includes(language === 'en' ? 'Code references' : '代码位置'));
      // Container panels also contain the legitimate SVG icon on the Enter button.
      assert.doesNotMatch(panel, /<img|<svg\s+onload|<script/);
    }
  }
});

test('chrome rerender switches html lang, controls, banners and search labels together', () => {
  const r = renderRuntime();
  const data = model([node('a')]);
  data.diags = [{line: 9, level: 'warn', msg: 'backend diagnostic remains unchanged'}];
  r.get('searchBox').hidden = true;
  r.load(data, {});
  vm.runInContext('renderChrome()', r.context);
  assert.equal(r.context.document.documentElement.lang, 'en');
  assert.equal(r.get('search').placeholder, 'Search nodes');
  assert.equal(r.get('searchToggle').attrs['aria-label'], 'Search nodes');
  assert.match(r.get('banner').innerHTML, /Line 9/);
  vm.runInContext('language = "zh"; renderChrome()', r.context);
  assert.equal(r.context.document.documentElement.lang, 'zh-CN');
  assert.equal(r.get('search').placeholder, '搜索节点');
  assert.equal(r.get('searchToggle').attrs['aria-label'], '搜索节点');
  assert.match(r.get('banner').innerHTML, /第 9 行/);
  assert.match(r.get('banner').innerHTML, /backend diagnostic remains unchanged/);
  vm.runInContext('language = "en"; renderChrome()', r.context);
  assert.equal(r.context.document.documentElement.lang, 'en');
  assert.equal(r.get('theme').title, 'Switch to dark');
});

test('scoped cards show outside link badge and active selection isolates connected edges and peers', () => {
  const dagreStub = {graphlib: {Graph: class {
    setGraph() {}
    setDefaultEdgeLabel() {}
    setNode(id, v) { (this._n ||= new Map()).set(id, {x: 100, y: 100, width: v.width || 244, height: v.height || 118}); }
    setEdge(a, b) { (this._e ||= new Map()).set(a + '\u0000' + b, {points: [{x: 0, y: 0}, {x: 50, y: 50}, {x: 100, y: 100}]}); }
    setParent() {}
    node(id) { return this._n.get(id) || {x: 0, y: 0, width: 200, height: 100}; }
    edge(a, b) { return this._e.get(a + '\u0000' + b); }
    graph() { return {width: 600, height: 400}; }
  }}, layout() {}};
  const r = renderRuntime({dagre: dagreStub});
  const nodes = [
    node('area', {children: ['worker', 'hub', 'isolated']}),
    node('worker', {parent: 'area', title: 'Daily worker'}),
    node('hub', {parent: 'area', kind: 'core', title: 'Hub'}),
    node('isolated', {parent: 'area', title: 'Isolated'}),
    node('ext_a', {title: 'Outside store A'}),
    node('ext_b', {title: 'Outside store B'}),
    node('ext_caller', {title: 'Outside caller'})
  ];
  const edges = [
    edge('worker', 'ext_a', false, {label: 'read batch'}),
    edge('worker', 'ext_b', false, {label: 'read bars'}),
    edge('hub', 'ext_a', false, {label: 'sync'}),
    edge('ext_caller', 'hub', false, {label: 'query'}),
    edge('isolated', 'hub', false, {label: 'local call'})
  ];
  const data = model(nodes, edges);

  // Scoped view without outer links: worker has 2 outgoing outside deps, hub has 1 out + 1 in, isolated has 0 outside links.
  r.load(data, {scope: 'area'});
  vm.runInContext('renderMap()', r.context);
  const scopedNodes = r.get('nodes').innerHTML;
  assert.match(scopedNodes, /data-hood="worker">[\s\S]*?2<\/span>/);
  assert.match(scopedNodes, /2 outside dependencies; click for neighbourhood view/);
  assert.match(scopedNodes, /data-hood="hub">[\s\S]*?2<\/span>/);
  assert.match(scopedNodes, /Outside links: 1 dependencies, 1 dependents; click for neighbourhood view/);
  assert.doesNotMatch(scopedNodes, /data-hood="isolated"/);

  // Neighbourhood view with centre selected: only edges touching worker are hot/labelled; unrelated edges fade and stay behind hot edges.
  r.load(data, {hood: 'worker', sel: 'worker', hops: 2});
  vm.runInContext('renderMap()', r.context);
  const edgesSvg = r.get('edges').innerHTML;
  const pillsSvg = r.get('pills').innerHTML;
  const hoodNodes = r.get('nodes').innerHTML;
  assert.match(edgesSvg, /class="edge hot"[^>]*opacity="1" marker-start="url\(#aro\)" marker-end="url\(#arh\)"/);
  assert.match(edgesSvg, /class="edge"[^>]*opacity="0\.15" marker-end="url\(#ar\)"/);
  assert.ok(edgesSvg.lastIndexOf('opacity="0.15"') < edgesSvg.indexOf('class="edge hot"'), 'hot edges must be drawn on top of faded edges');
  assert.match(pillsSvg, /read batch/);
  assert.doesNotMatch(pillsSvg, /sync/, 'unrelated edge labels must not render while a card is selected');
  assert.match(hoodNodes, /class="node biz sel centre"[^>]*data-id="worker"/);
  assert.match(hoodNodes, /class="node biz peer"[^>]*data-id="ext_a"/);
  assert.match(hoodNodes, /class="node core dim"[^>]*data-id="hub"/);
});

const vocabularyScript = readFileSync(new URL('./vocabulary.js', import.meta.url), 'utf8');
function vocabularyRuntime(data, language = 'en', extra = {}) {
  const r = runtime(language, extra);
  vm.runInContext(vocabularyScript, r.context, {timeout: 1000});
  const create = vm.runInContext('createVocabularyViewer', r.context);
  return {...r, create, vocab: create(data, language)};
}
function vocabularyModel() {
  const data = model([node('checkout', {title: 'Checkout <mock>', terms: ['sales.cancel_order']})]);
  data.version = '123456abcdef';
  data.vocabulary = [{schema: 1, context: {id: 'sales', language: 'zh-CN', names: {'zh-CN': '销售', en: 'Sales'}, description: '范围只包含虚构订单履约。'}, terms: [
    {id: 'cancel_order', names: {'zh-CN': '取消订单', en: 'Cancel order'}, aliases: {'zh-CN': ['撤单'], en: ['Cancel purchase']},
      definition: '停止虚构订单履约。' + '长定义。'.repeat(800) + '末尾限制。', exclusions: ['不代表退款完成。'],
      distinctions: [{term: 'sales.refund', note: '退款处理款项，不处理履约。'}], caveats: ['unverified: 尚未核对'],
      examples: ['example-only-needle'], refs: ['fictional.go#Ref-only-needle'], nodes: ['checkout']},
    {id: 'refund', names: {'ZH-cn': '退款'}, definition: '退回款项。'},
  ]}, {schema: 1, context: {id: 'billing', language: 'en', names: {en: 'Billing'}, description: 'Fictional billing scope.'}, terms: [
    {id: 'stop', names: {en: 'Cancel order'}, definition: 'Stop a fictional invoice.', aliases: {'zh-CN': ['撤单']}},
  ]}];
  return data;
}

test('vocabulary search keeps ambiguous candidates, scopes deterministically and does not fan out context matches', () => {
  const {vocab} = vocabularyRuntime(vocabularyModel());
  const ids = (q, scope) => plain(vocab.search(q, scope).terms.map((e) => e.id));
  assert.deepEqual(ids('撤单'), ['billing.stop', 'sales.cancel_order']);
  assert.deepEqual(ids('CANCEL ORDER'), ['billing.stop', 'sales.cancel_order']);
  assert.deepEqual(ids('撤单', 'sales'), ['sales.cancel_order']);
  for (const q of ['sales.cancel_order', 'cancel purchase', '末尾限制', '不代表退款完成', '不处理履约']) assert.deepEqual(ids(q), ['sales.cancel_order']);
  assert.deepEqual(ids('范围只包含'), []);
  assert.deepEqual(plain(vocab.search('范围只包含').contexts.map((v) => v.context.id)), ['sales']);
  assert.deepEqual(ids('example-only-needle'), []);
  assert.deepEqual(ids('Ref-only-needle'), []);
  assert.match(vocab.resultsHTML('missing'), /does not prove/);
  assert.match(vocab.termHTML(''), /Choose a term/);
  assert.doesNotMatch(vocab.termHTML(''), /Stop a fictional invoice/);
});

test('vocabulary renders canonical bilingual names without translating original prose; absent language falls back', () => {
  const data = vocabularyModel();
  for (const language of ['en', 'zh']) {
    const {vocab} = vocabularyRuntime(data, language);
    const panel = vocab.termHTML('sales.cancel_order');
    for (const source of ['取消订单', 'Cancel order', 'sales.cancel_order', '销售', 'Sales', '停止虚构订单履约。', '末尾限制。', '不代表退款完成。', '退款处理款项，不处理履约。', 'unverified: 尚未核对']) assert.ok(panel.includes(source), source);
    assert.match(panel, /Authoritative prose language|权威原文语言/);
    assert.match(panel, /lang="zh-CN"/);
    assert.match(panel, /data-vocab-term="sales.refund"/);
    assert.match(panel, /data-vocab-node="checkout"/);
    assert.match(panel, /Checkout &lt;mock&gt;/);
    assert.match(panel, /<details><summary>(Aliases|别名)/);
    assert.match(vocab.termHTML('sales.refund'), /退款/);
    assert.match(vocab.nodeTerms(data.nodes[0]), /data-vocab-term="sales.cancel_order"/);
    assert.equal(vocab.nodeTerms(node('unbound')), '');
    assert.equal(vocab.canonical({'ZH-cn': '退款'}, 'zh-CN'), '退款');
    assert.equal(vocab.canonical({'zh-CN': '取消订单', en: 'Cancel order'}, 'zh-CN'), language === 'en' ? 'Cancel order' : '取消订单');
  }
});

test('vocabulary escapes every free-text field and never turns evidence into executable links', () => {
  const data = vocabularyModel();
  const attack = '<img src=x onerror="bad()"> & \'mock\'';
  const v = data.vocabulary[0], term = v.terms[0];
  v.context.names.en = attack; v.context.description = attack;
  term.names.en = attack; term.definition = attack; term.aliases.en = [attack];
  term.exclusions = [attack]; term.distinctions[0].note = attack;
  term.caveats = ['open: ' + attack]; term.examples = [attack]; term.refs = ['javascript:' + attack];
  const {vocab} = vocabularyRuntime(data);
  for (const markup of [vocab.termHTML('sales.cancel_order'), vocab.resultsHTML(''), vocab.nodeTerms(data.nodes[0])]) {
    assert.doesNotMatch(markup, /<img|<script|href="javascript:/);
    assert.match(markup, /&lt;img/);
    assert.match(markup, /&quot;bad\(\)&quot;/);
  }
});

test('vocabulary mounted controller refreshes one snapshot, preserves search, signals stale and navigates nodes', () => {
  // DOM sinks exercise the production controller; native dialog focus/layout is checked in-browser.
  const elements = new Map(), listeners = new Map();
  let focused = '', data = vocabularyModel(), disconnected = false, language = 'en', jumped = '';
  const get = (id) => {
    if (!elements.has(id)) elements.set(id, {id, value: '', attrs: {}, innerHTML: '', textContent: '', hidden: false, open: false, isConnected: true,
      handlers: {}, setAttribute(key, value) { this.attrs[key] = value; },
      insertBefore(child) { elements.set(child.id, child); }, appendChild(child) { elements.set(child.id, child); },
      addEventListener(type, handler) { this.handlers[type] = handler; }, focus() { focused = this.id; }, scrollIntoView() {},
      showModal() { this.open = true; }, close() { this.open = false; this.handlers.close?.(); }});
    return elements.get(id);
  };
  let generated = 0;
  const document = {getElementById: get, createElement: () => get(`generated-${++generated}`), body: get('body'),
    addEventListener(type, handler) { listeners.set(type, handler); }};
  const r = vocabularyRuntime(data, 'en', {document});
  const mount = vm.runInContext('mountVocabularyViewer', r.context);
  const ui = mount(() => data, () => language, () => disconnected, (id) => { jumped = id; });
  const trigger = (dataset) => listeners.get('click')({target: {closest: (selector) =>
    selector === '[data-vocab-term]' && dataset.vocabTerm || selector === '[data-vocab-node]' && dataset.vocabNode ? {dataset} : null}});
  const button = get('vocabularyToggle');
  assert.equal(button.attrs['aria-haspopup'], 'dialog');
  button.handlers.click();
  assert.equal(ui.isOpen(), true);
  assert.equal(focused, 'vocabularySearch');
  get('vocabularySearch').value = '撤单'; get('vocabularySearch').handlers.input();
  assert.match(get('vocabularyResults').innerHTML, /billing.stop/);
  assert.match(get('vocabularyResults').innerHTML, /sales.cancel_order/);
  trigger({vocabTerm: 'sales.cancel_order'});
  assert.equal(focused, 'vocabularyTerm');
  assert.match(get('vocabularyTerm').innerHTML, /不代表退款完成/);
  get('vocabularySearch').value = 'no such concept'; get('vocabularySearch').handlers.input();
  assert.doesNotMatch(get('vocabularyTerm').innerHTML, /不代表退款完成/);
  assert.match(get('vocabularyTerm').innerHTML, /Choose a term/);
  get('vocabularySearch').value = '撤单'; get('vocabularySearch').handlers.input();
  trigger({vocabTerm: 'sales.cancel_order'});
  data = structuredClone(data); data.diags = [{level: 'error'}]; ui.render();
  assert.equal(get('vocabularyStale').hidden, false);
  assert.equal(get('vocabularySearch').value, '撤单');
  assert.match(get('vocabularySnapshot').textContent, /123456abcdef/);
  data.diags = []; disconnected = true; ui.render();
  assert.equal(get('vocabularyStale').hidden, false);
  disconnected = false; data.version = 'abcdef123456'; data.vocabulary[0].terms[0].definition = '更新后的完整定义。';
  ui.render();
  assert.equal(get('vocabularyStale').hidden, true);
  assert.match(get('vocabularySnapshot').textContent, /abcdef123456/);
  assert.match(get('vocabularyTerm').innerHTML, /更新后的完整定义/);
  language = 'zh'; ui.render();
  assert.equal(button.textContent, '业务词库');
  assert.match(get('vocabularySnapshot').textContent, /快照/);
  get('vocabularyContext').value = 'billing'; get('vocabularyContext').handlers.change();
  assert.doesNotMatch(get('vocabularyResults').innerHTML, /sales.cancel_order/);
  assert.match(get('vocabularyTerm').innerHTML, /请选择术语/);
  trigger({vocabTerm: 'sales.cancel_order'});
  data.vocabulary[0].terms.shift(); ui.render();
  assert.match(get('vocabularyTerm').innerHTML, /已不包含该术语/);
  trigger({vocabNode: 'checkout'});
  assert.equal(jumped, 'checkout'); assert.equal(ui.isOpen(), false);
  data.vocabulary = []; ui.render();
  assert.equal(button.hidden, true);
});
