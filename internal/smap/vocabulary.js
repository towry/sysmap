"use strict";
let vocabularyUI;

// Pure projection of the same snapshot used by the map. No sidecar fetch or translation.
function createVocabularyViewer(data, language) {
  const esc = viewerEscape;
  const labels = {
    title: ["Business vocabulary", "业务词库"], search: ["Search terms and aliases", "搜索术语与别名"],
    scope: ["Context", "业务上下文"], all: ["All contexts", "全部上下文"], close: ["Close", "关闭"],
    definition: ["Definition", "定义"], exclusions: ["Exclusions", "不包含"], distinctions: ["Distinctions", "辨析"],
    caveats: ["Caveats · not verified business truth", "待确认 · 不代表业务已核实"],
    aliases: ["Aliases", "别名"], examples: ["Examples", "例子"], refs: ["Evidence references", "证据引用"],
    nodes: ["Architecture nodes", "架构节点"], snapshot: ["Snapshot", "快照"],
    stale: ["Showing the last complete snapshot; source errors or connection lost.", "源有错误或连接中断，显示上次完整快照。"],
    original: ["Authoritative prose language", "权威原文语言"],
    choose: ["Choose a term; same names can have different meanings across contexts.", "请选择术语；不同上下文中的同名词可能含义不同。"],
    empty: ["No matches in this snapshot. This does not prove the concept is absent from the business.", "本快照没有匹配项，不代表业务中不存在该概念。"],
    missing: ["This term is no longer in the current snapshot.", "当前快照已不包含该术语。"],
    unbound: ["No architecture nodes linked.", "尚未关联架构节点。"],
  };
  const text = (key) => labels[key][language === "zh" ? 1 : 0];
  const compare = (a, b) => a < b ? -1 : a > b ? 1 : 0;
  const contexts = [...(data.vocabulary || [])].sort((a, b) => compare(a.context.id, b.context.id));
  const terms = contexts.flatMap((v) => v.terms.map((term) => ({id: `${v.context.id}.${term.id}`, term, context: v.context})))
    .sort((a, b) => compare(a.id, b.id));
  const byTerm = new Map(terms.map((entry) => [entry.id, entry]));
  const byNode = new Map(data.nodes.map((n) => [n.id, n]));
  function canonical(names, original) {
    const entries = Object.entries(names);
    return (entries.find(([key]) => key.toLowerCase() === language.toLowerCase()) ||
      entries.find(([key]) => key.toLowerCase().split("-")[0] === language) ||
      entries.find(([key]) => key.toLowerCase() === original.toLowerCase()) || entries[0] || ["", ""])[1];
  }
  function namesHTML(names, original) {
    const preferred = canonical(names, original);
    return Object.entries(names).sort(([a], [b]) => compare(a, b))
      .map(([tag, name]) => `<span lang="${esc(tag)}"${name === preferred ? ' class="vocab-preferred"' : ""}>${esc(name)} <small>${esc(tag)}</small></span>`).join(" · ");
  }
  const termLink = (id) => {
    const entry = byTerm.get(id);
    return `<button type="button" class="vocab-link" data-vocab-term="${esc(id)}">${entry ? namesHTML(entry.term.names, entry.context.language) : esc(id)}<code>${esc(id)}</code></button>`;
  };
  function search(query = "", scope = "") {
    const q = query.trim().toLowerCase();
    const contains = (s) => String(s).toLowerCase().includes(q);
    const allowed = (c) => !scope || c.id === scope;
    // Context-only matches remain context candidates, not invented term matches.
    const matchedContexts = contexts.filter((v) => allowed(v.context) && (!q ||
      [v.context.id, v.context.description, ...Object.values(v.context.names)].some(contains)));
    const matchedTerms = terms.filter(({id, term, context}) => allowed(context) && (!q || [
      id, ...Object.values(term.names), ...Object.values(term.aliases || {}).flat(), term.definition,
      ...(term.exclusions || []), ...(term.distinctions || []).map((d) => d.note),
    ].some(contains)));
    return {contexts: matchedContexts, terms: matchedTerms};
  }
  function resultsHTML(query, scope) {
    const result = search(query, scope);
    if (!result.contexts.length && !result.terms.length) return `<p class="lab">${text("empty")}</p>`;
    return contexts.map((v) => {
      const matches = result.terms.filter((e) => e.context.id === v.context.id);
      if (!matches.length && !result.contexts.includes(v)) return "";
      return `<section class="vocab-context"><h3>${namesHTML(v.context.names, v.context.language)} <code>${esc(v.context.id)}</code></h3><p lang="${esc(v.context.language)}">${esc(v.context.description)}</p><ul>${matches.map((e) => `<li>${termLink(e.id)}</li>`).join("")}</ul></section>`;
    }).join("");
  }
  function termHTML(id) {
    if (!id) return `<p class="lab">${text("choose")}</p>`;
    const entry = byTerm.get(id);
    if (!entry) return `<p role="status">${text("missing")} <code>${esc(id)}</code></p>`;
    const {term, context} = entry;
    const list = (key, items) => items && items.length ? `<section class="vocab-${key}"><h3>${text(key)}</h3><ul lang="${esc(context.language)}">${items.map((s) => `<li>${esc(s)}</li>`).join("")}</ul></section>` : "";
    const distinctions = (term.distinctions || []).map((d) => `<li>${termLink(d.term)}<p lang="${esc(context.language)}">${esc(d.note)}</p></li>`).join("");
    const aliases = Object.entries(term.aliases || {}).sort(([a], [b]) => compare(a, b)).map(([tag, values]) =>
      `<li lang="${esc(tag)}">${esc(values.join(" · "))} <small>${esc(tag)}</small></li>`).join("");
    const nodes = (term.nodes || []).map((nodeID) => `<li><button type="button" class="vocab-link" data-vocab-node="${esc(nodeID)}">${esc((byNode.get(nodeID) || {}).title || nodeID)}<code>${esc(nodeID)}</code></button></li>`).join("");
    return `<h2>${namesHTML(term.names, context.language)}</h2><code>${esc(id)}</code>
      <p class="lab">${text("scope")}: ${namesHTML(context.names, context.language)} · <code>${esc(context.id)}</code></p>
      <p lang="${esc(context.language)}">${esc(context.description)}</p><p class="lab">${text("original")}: <code>${esc(context.language)}</code></p>
      <h3>${text("definition")}</h3><p class="vocab-prose" lang="${esc(context.language)}">${esc(term.definition)}</p>
      ${list("exclusions", term.exclusions)}${distinctions ? `<section><h3>${text("distinctions")}</h3><ul>${distinctions}</ul></section>` : ""}${list("caveats", term.caveats)}
      ${aliases ? `<details><summary>${text("aliases")}</summary><ul>${aliases}</ul></details>` : ""}
      ${(term.examples || []).length ? `<details><summary>${text("examples")}</summary>${list("examples", term.examples)}</details>` : ""}
      ${(term.refs || []).length ? `<details><summary>${text("refs")}</summary><ul>${term.refs.map((r) => `<li><code>${esc(r)}</code></li>`).join("")}</ul></details>` : ""}
      <h3>${text("nodes")}</h3>${nodes ? `<ul>${nodes}</ul>` : `<p class="lab">${text("unbound")}</p>`}`;
  }
  function nodeTerms(n) {
    return (n.terms || []).length ? `<section class="vocab-node-terms"><h3>${text("title")}</h3><ul>${n.terms.map((id) => `<li>${termLink(id)}</li>`).join("")}</ul></section>` : "";
  }
  return {text, contexts, search, canonical, namesHTML, resultsHTML, termHTML, nodeTerms};
}

function mountVocabularyViewer(getData, getLanguage, isDisconnected, goNode) {
  const esc = viewerEscape;
  const button = document.createElement("button");
  button.id = "vocabularyToggle"; button.className = "btn";
  button.setAttribute("aria-controls", "vocabularyDrawer");
  button.setAttribute("aria-haspopup", "dialog");
  document.getElementById("side").insertBefore(button, document.getElementById("impactList"));
  const drawer = document.createElement("dialog");
  drawer.id = "vocabularyDrawer"; drawer.setAttribute("aria-labelledby", "vocabularyTitle");
  drawer.innerHTML = `<header><h2 id="vocabularyTitle"></h2><button type="button" class="btn" id="vocabularyClose"></button></header>
    <p id="vocabularySnapshot" class="lab"></p><p id="vocabularyStale" role="status" hidden></p>
    <div class="vocab-controls"><label><span id="vocabularySearchLabel"></span><input type="search" id="vocabularySearch"></label>
    <label><span id="vocabularyContextLabel"></span><select id="vocabularyContext"></select></label></div>
    <div class="vocab-columns"><div id="vocabularyResults" aria-live="polite"></div><article id="vocabularyTerm" tabindex="-1"></article></div>`;
  document.body.appendChild(drawer);
  const el = (id) => document.getElementById(id);
  let selected = "", view, returnFocus;
  function renderResults() {
    el("vocabularyResults").innerHTML = view.resultsHTML(el("vocabularySearch").value, el("vocabularyContext").value);
  }
  function render() {
    const data = getData();
    view = createVocabularyViewer(data, getLanguage());
    button.hidden = !view.contexts.length;
    if (button.hidden && drawer.open) drawer.close();
    button.textContent = view.text("title");
    el("vocabularyTitle").textContent = view.text("title");
    el("vocabularyClose").textContent = view.text("close");
    el("vocabularySearchLabel").textContent = view.text("search");
    el("vocabularyContextLabel").textContent = view.text("scope");
    const scope = el("vocabularyContext").value;
    el("vocabularyContext").innerHTML = `<option value="">${view.text("all")}</option>` + view.contexts.map((v) =>
      `<option value="${esc(v.context.id)}">${esc(view.canonical(v.context.names, v.context.language))} · ${esc(v.context.id)}</option>`).join("");
    if (view.contexts.some((v) => v.context.id === scope)) el("vocabularyContext").value = scope;
    el("vocabularySnapshot").textContent = `${view.text("snapshot")}: ${data.version}`;
    el("vocabularyStale").hidden = !isDisconnected() && !(data.diags || []).some((d) => d.level === "error");
    el("vocabularyStale").textContent = view.text("stale");
    renderResults();
    el("vocabularyTerm").innerHTML = view.termHTML(selected);
  }
  function show(id, trigger) {
    selected = id || "";
    render();
    if (!drawer.open) { returnFocus = trigger; drawer.showModal(); el("vocabularySearch").focus(); }
    if (id) { el("vocabularyTerm").focus(); el("vocabularyTerm").scrollIntoView({block: "start"}); }
  }
  button.addEventListener("click", () => show("", button));
  el("vocabularyClose").addEventListener("click", () => drawer.close());
  drawer.addEventListener("close", () => { if (returnFocus && returnFocus.isConnected) returnFocus.focus(); else button.focus(); });
  // Keep the map's Escape, /, zoom and arrow shortcuts out of the modal.
  drawer.addEventListener("keydown", (event) => event.stopPropagation());
  el("vocabularySearch").addEventListener("input", () => { selected = ""; render(); });
  el("vocabularyContext").addEventListener("change", () => { selected = ""; render(); });
  document.addEventListener("click", (event) => {
    const term = event.target.closest("[data-vocab-term]");
    if (term) { show(term.dataset.vocabTerm, term); return; }
    const node = event.target.closest("[data-vocab-node]");
    if (node) { drawer.close(); goNode(node.dataset.vocabNode); }
  });
  render();
  return {render, isOpen: () => drawer.open, nodeTerms: (n) => view.nodeTerms(n)};
}
