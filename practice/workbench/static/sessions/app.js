const app = document.getElementById("app");
const PAGE = 50;
const VIEWS = { thread: "对话", step: "单步", report: "报告" };
// 工作台把会话页挂在 /sessions/ 下，接口路径统一带前缀。
const API = "/sessions";

// pendingMid survives a hash-driven re-render so a cross-page jump still lands
// on the requested message (same-page jumps scroll immediately).
let pendingMid = null;
// pendingScrollTop is set by a plain page move: the next thread render must
// start at the top of the new page instead of keeping the old scroll position.
let pendingScrollTop = false;
// threadNavState is non-null only while the thread view is mounted; keyboard
// shortcuts read it and step/report/list clear it.
let threadNavState = null;
// timelineCache stores promises so a session's /timeline is fetched once and
// shared by the turn dropdown and the right rail. Entries are capped to avoid
// retaining huge timelines for every visited session.
const timelineCache = new Map();
const TIMELINE_CACHE_MAX = 8;
const reqCache = new Map();
const segCache = new Map();

// sessionHref builds the detail URL. `?o=` keeps the existing pagination
// contract; view/at are additive and omitted for the default thread view.
function sessionHref(id, { o = 0, view = "thread", at = null } = {}) {
  const q = new URLSearchParams();
  if (o) q.set("o", String(o));
  if (view !== "thread") q.set("view", view);
  if (at != null) q.set("at", String(at));
  const s = q.toString();
  return `#/session/${id}${s ? "?" + s : ""}`;
}

function parseSessionHash() {
  const m = (location.hash || "").match(/^#\/session\/([^?]+)(?:\?(.*))?$/);
  if (!m) return null;
  const q = new URLSearchParams(m[2] || "");
  return {
    id: m[1],
    o: q.has("o") ? Number(q.get("o")) || 0 : 0,
    view: VIEWS[q.get("view")] ? q.get("view") : "thread",
    at: q.has("at") ? Number(q.get("at")) : null,
  };
}

const filters = { scope: "today", sort: "usage", source: "", repo: "", month: "", q: "", top: "", offset: 0 };

function h(tag, props = {}, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (k === "class") el.className = v;
    else if (k === "onclick") el.onclick = v;
    else el[k] = v;
  }
  for (const c of children) if (c != null) el.append(c);
  return el;
}

async function api(path, opts) {
  const res = await fetch(API + path, opts);
  if (res.status === 401) {
    // 会话中途失效：带上当前视图，登录后回到原位。
    location.href = "/login?next=" + encodeURIComponent(location.pathname + location.hash);
    throw new Error("未登录");
  }
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(body.error || res.statusText);
  return body;
}

function fmtTime(ms) {
  return ms ? new Date(ms).toLocaleString() : "—";
}

function fmtTokens(n) {
  if (n >= 1e9) return (n / 1e9).toFixed(2) + "B";
  if (n >= 1e6) return (n / 1e6).toFixed(1) + "M";
  if (n >= 1e3) return (n / 1e3).toFixed(1) + "k";
  return String(n);
}

// fmtWhen keeps the list scannable: time only for today, date + time before.
function fmtWhen(ms) {
  if (!ms) return "—";
  const d = new Date(ms), now = new Date();
  const sameDay = d.getFullYear() === now.getFullYear()
    && d.getMonth() === now.getMonth() && d.getDate() === now.getDate();
  const hm = d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  return sameDay ? hm : `${d.getMonth() + 1}/${d.getDate()} ${hm}`;
}

// repoName mirrors the server's basename grouping: the list shows the
// repository, not the full checkout path (hover reveals the path).
function repoName(dir) {
  const s = String(dir || "").replace(/\/+$/, "");
  return s ? s.split("/").pop() : "";
}

function scopeLabel(scope) {
  return { today: "今日", "7d": "近7天", all: "累计" }[scope] || scope;
}

function fmtBytes(n) {
  if (n >= 1048576) return (n / 1048576).toFixed(1) + "MB";
  if (n >= 1024) return (n / 1024).toFixed(1) + "KB";
  return n + "B";
}

const TYPE_COLORS = { tool: "#a78bfa", reasoning: "#8b98ad", text: "#4da3ff" };
function typeColor(t) { return TYPE_COLORS[t] || "#55606e"; }

function showErr(err) {
  app.replaceChildren(h("p", { class: "err", textContent: String(err.message || err) }));
}

function select(options, value, onchange) {
  const el = h("select", { onchange: (e) => { onchange(e.target.value); } });
  el.append(h("option", { value: "", textContent: "all" }));
  for (const f of options) {
    const opt = h("option", { value: f.value, textContent: `${f.value || "(none)"} (${f.count})` });
    if (f.value === value) opt.selected = true;
    el.append(opt);
  }
  return el;
}

function pager(total, offset, move) {
  const bar = h("div", { class: "pager" });
  const prev = h("button", { textContent: "← prev", onclick: () => move(Math.max(0, offset - PAGE)) });
  const next = h("button", { textContent: "next →", onclick: () => move(offset + PAGE) });
  prev.disabled = offset <= 0;
  next.disabled = offset + PAGE >= total;
  const first = total === 0 ? 0 : offset + 1;
  const last = Math.min(offset + PAGE, total);
  bar.append(prev, h("span", { class: "muted", textContent: `${first}–${last} of ${total}` }), next);
  return bar;
}

// loadTimeline fetches /timeline once per session and caches the promise so
// the turn dropdown and rail share one request. A failed request is evicted
// so a later visit can retry; the page pager still works without it.
function loadTimeline(id) {
  if (timelineCache.has(id)) return timelineCache.get(id);
  const p = api(`/api/sessions/${id}/timeline`).catch(() => {
    timelineCache.delete(id);
    return null;
  });
  timelineCache.set(id, p);
  if (timelineCache.size > TIMELINE_CACHE_MAX) {
    timelineCache.delete(timelineCache.keys().next().value);
  }
  return p;
}

function isTypingTarget(el) {
  const tag = ((el && el.tagName) || "").toLowerCase();
  return tag === "input" || tag === "select" || tag === "textarea" || !!(el && el.isContentEditable);
}

// threadNav builds the fixed bottom pager. total/offset are in messages;
// move(offset, mid) changes page and jump(index, mid) jumps to a message index.
function threadNav(total, offset, move, jump) {
  const pages = Math.max(1, Math.ceil(total / PAGE));
  const page = Math.min(pages, Math.floor(offset / PAGE) + 1);
  const bar = h("div", { class: "thread-nav" });
  const inner = h("div", { class: "thread-nav-inner" });

  const first = h("button", { textContent: "⏮ 首", title: "首页" });
  const prev = h("button", { textContent: "←", title: "上一页" });
  const next = h("button", { textContent: "→", title: "下一页" });
  const last = h("button", { textContent: "尾 ⏭", title: "末页" });
  const input = h("input", {
    class: "page-input", type: "number", min: "1", max: String(pages),
    value: String(page), inputMode: "numeric", title: "输入页码后回车跳转",
  });
  const totalEl = h("span", { textContent: String(pages) });
  const turnSel = h("select", { class: "turn-select" });
  const turnWrap = h("label", { class: "turn-wrap" }, "轮次 ", turnSel);
  turnWrap.style.display = "none";

  const goPage = (v) => {
    const p = Math.max(1, Math.min(pages, Number(v) || 1));
    move((p - 1) * PAGE);
  };
  first.onclick = () => move(0);
  prev.onclick = () => move(Math.max(0, offset - PAGE));
  next.onclick = () => move(Math.min((pages - 1) * PAGE, offset + PAGE));
  last.onclick = () => move((pages - 1) * PAGE);
  input.onkeydown = (e) => {
    if (e.key === "Enter") {
      goPage(input.value);
      input.blur();
    }
  };
  input.onchange = () => goPage(input.value);

  first.disabled = prev.disabled = page <= 1;
  next.disabled = last.disabled = page >= pages;
  if (total === 0) {
    first.disabled = prev.disabled = next.disabled = last.disabled = true;
    input.disabled = true;
  }

  inner.append(first, prev,
    h("span", { class: "page-wrap" }, "第 ", input, " / ", totalEl, " 页"),
    next, last,
    h("span", { class: "nav-sep hide-mobile" }),
    turnWrap,
    h("span", { class: "kbd-hint hide-mobile", textContent: "[ ] 翻页 · Shift 首尾" }));
  bar.append(inner);

  const setTurns = (turns) => {
    turnSel.replaceChildren(new Option("跳转轮次…", ""));
    if (!turns || !turns.length) {
      turnWrap.style.display = "none";
      return;
    }
    turns.forEach((t, k) => {
      const text = t.text || "(no text)";
      const label = `#${k} ${text.length > 34 ? text.slice(0, 33) + "…" : text}`;
      turnSel.append(new Option(label, String(k)));
    });
    turnSel.onchange = () => {
      if (turnSel.value === "") return;
      const k = Number(turnSel.value);
      turnSel.value = "";
      const t = turns[k];
      if (t) jump(t.index, t.user_id);
    };
    turnWrap.style.display = "";
  };
  return { el: bar, setTurns };
}

// threadRail is the slim right-edge minimap: page ticks + turn markers.
// It sits in the 10% right margin and never changes the content width.
function threadRail(total, offset, move, jump) {
  const pages = Math.max(1, Math.ceil(total / PAGE));
  const page = Math.min(pages, Math.floor(offset / PAGE) + 1);
  const tip = h("div", { class: "rail-tip" });
  const ticks = h("div", { class: "rail-ticks" });
  const thumb = h("div", { class: "rail-thumb" });
  const track = h("div", { class: "rail-track" }, ticks, thumb);
  const rail = h("div", { class: "rail" }, track);
  if (total === 0 || pages <= 1) rail.style.display = "none";

  const showTip = (text, y) => {
    tip.textContent = text;
    const r = track.getBoundingClientRect();
    tip.style.right = (window.innerWidth - r.left + 10) + "px";
    tip.style.top = y + "px";
    tip.style.display = "block";
  };
  const hideTip = () => { tip.style.display = "none"; };

  const setTurns = (turns) => {
    ticks.replaceChildren();
    for (let p = 1; p <= pages; p++) {
      const tick = h("div", { class: "rail-tick" + (p === page ? " current" : "") });
      tick.style.top = ((p - 1) / pages * 100) + "%";
      tick.title = `第 ${p} 页 · 消息 ${(p - 1) * PAGE + 1}–${Math.min(p * PAGE, total)}`;
      ticks.append(tick);
    }
    if (total > 0) {
      (turns || []).forEach((t, k) => {
        const idx = Math.max(0, Math.min(total - 1, t.index));
        const turnPage = Math.floor(idx / PAGE) + 1;
        const mark = h("div", { class: "rail-turn" });
        mark.style.top = (idx / total * 100) + "%";
        mark.title = `#${k} ${t.text || ""} · 第 ${turnPage} 页`;
        mark.onclick = (e) => { e.stopPropagation(); jump(t.index, t.user_id); };
        mark.onmouseenter = (e) => showTip(`#${k} ${t.text || ""} · 第 ${turnPage} 页`, e.clientY);
        mark.onmouseleave = hideTip;
        ticks.append(mark);
      });
    }
    thumb.style.top = ((page - 1) / pages * 100) + "%";
    thumb.style.height = Math.max(6, 100 / pages) + "%";
  };
  setTurns([]);

  track.addEventListener("mousemove", (e) => {
    if (e.target.closest(".rail-turn")) return;
    const r = track.getBoundingClientRect();
    const ratio = Math.min(1, Math.max(0, (e.clientY - r.top) / r.height));
    const p = Math.min(pages, Math.floor(ratio * pages) + 1);
    showTip(`第 ${p} 页 · 消息 ${(p - 1) * PAGE + 1}–${Math.min(p * PAGE, total)}`, e.clientY);
  });
  track.addEventListener("mouseleave", hideTip);
  track.addEventListener("click", (e) => {
    if (e.target.closest(".rail-turn")) return;
    const r = track.getBoundingClientRect();
    const ratio = Math.min(1, Math.max(0, (e.clientY - r.top) / r.height));
    move(Math.min((pages - 1) * PAGE, Math.floor(ratio * pages) * PAGE));
  });
  return { el: rail, tip, setTurns };
}

async function renderList() {
  threadNavState = null;
  app.classList.remove("detail", "thread-nav-on");
  app.replaceChildren(h("p", { class: "muted", textContent: "loading…" }));

  const params = new URLSearchParams({
    scope: filters.scope, sort: filters.sort, repo: filters.repo, q: filters.q,
    top: filters.top, limit: PAGE, offset: filters.offset,
  });
  if (filters.source) params.set("source", filters.source);
  if (filters.scope === "all" && filters.month) params.set("month", filters.month);
  const [meta, list] = await Promise.all([
    api("/api/meta"),
    api("/api/sessions?" + params),
  ]);

  const label = scopeLabel(filters.scope);
  const sum = list.summary || {};
  const cache = (sum.cache_read || 0) + (sum.cache_write || 0);

  const scopes = h("div", { class: "scopes" });
  for (const s of [{ id: "today", label: "今日" }, { id: "7d", label: "近7天" }, { id: "all", label: "全部" }]) {
    const b = h("button", { class: filters.scope === s.id ? "active" : "", textContent: s.label });
    b.onclick = () => {
      filters.scope = s.id;
      filters.offset = 0;
      if (s.id !== "all") filters.month = "";
      renderList();
    };
    scopes.append(b);
  }

  const stat = (name, value, exact) =>
    h("span", { class: "usage-stat", title: exact != null ? String(exact) : "" },
      h("span", { class: "muted", textContent: name + " " }),
      h("strong", { textContent: fmtTokens(value || 0) }));
  const summary = h("div", { class: "usage-summary" },
    stat(label + " 总消耗", sum.total, sum.total),
    stat(label + " in", sum.input, sum.input),
    stat(label + " out", sum.output, sum.output),
    sum.calls != null ? h("span", { class: "muted", textContent: `${sum.calls} 次调用` }) : null,
    h("span", { class: "muted", textContent: `${sum.sessions || 0} 会话` }),
    (cache || sum.reasoning) ? h("span", { class: "muted",
      textContent: `cache ${fmtTokens(cache)} · reasoning ${fmtTokens(sum.reasoning || 0)}（已计入总消耗）` }) : null,
  );
  const head = h("div", { class: "usage-head" }, scopes, summary);

  const topOnly = h("input", { type: "checkbox" });
  topOnly.checked = filters.top === "1";
  topOnly.onchange = (e) => { filters.top = e.target.checked ? "1" : ""; filters.offset = 0; renderList(); };
  const sourceSel = h("select", { onchange: (e) => { filters.source = e.target.value; filters.offset = 0; renderList(); } });
  for (const [value, text] of [["", "全部来源"], ["agy", "agy"], ["opencode", "opencode"]]) {
    const opt = h("option", { value, textContent: text });
    if (filters.source === value) opt.selected = true;
    sourceSel.append(opt);
  }
  const sortSel = h("select", { onchange: (e) => { filters.sort = e.target.value; filters.offset = 0; renderList(); } });
  for (const [value, text] of [["usage", "按消耗"], ["recent", "按最近"]]) {
    const opt = h("option", { value, textContent: text });
    if (filters.sort === value) opt.selected = true;
    sortSel.append(opt);
  }
  const bar = h("div", { class: "filters" },
    h("input", { placeholder: "search title…", value: filters.q,
      oninput: (e) => { filters.q = e.target.value; },
      onkeydown: (e) => { if (e.key === "Enter") { filters.offset = 0; renderList(); } } }),
    sourceSel,
    select(meta.repos, filters.repo, (v) => { filters.repo = v; filters.offset = 0; renderList(); }),
    sortSel,
    h("label", { class: "top-only", title: "隐藏 subagent 子会话" }, topOnly, " 仅主会话"),
  );
  if (filters.scope === "all") {
    bar.append(select(meta.months, filters.month, (v) => { filters.month = v; filters.offset = 0; renderList(); }));
  }

  const table = h("table", { class: "sessions" },
    h("tr", {},
      h("th", { textContent: "会话" }),
      h("th", { class: "num", textContent: label + " in" }),
      h("th", { class: "num", textContent: label + " out" }),
      h("th", { class: "num", textContent: label + " cache" }),
      h("th", { class: "num", textContent: label + " 总消耗" }),
      h("th", { class: "when", textContent: "最后活跃" })),
  );
  for (const s of list.items) {
    const u = s.usage || {};
    const title = h("div", { class: "sess-title" },
      h("a", { href: sessionHref(s.id), textContent: s.title || "(untitled)" }),
      s.source === "agy" ? h("span", { class: "badge agy", textContent: "agy" }) : null,
      s.running ? h("span", { class: "badge running", textContent: "● 运行中" }) : null,
      s.parent_id ? h("span", { class: "badge sub", textContent: "sub" }) : null,
    );
    const subParts = [repoName(s.directory) || "—", s.model_id || "—", `${u.calls || 0} 次`];
    if (s.parent_title) subParts.push("↳ " + s.parent_title);
    const total = u.total || 0;
    const cacheTokens = (u.cache_read || 0) + (u.cache_write || 0);
    const cacheTitle = `read ${u.cache_read || 0} · write ${u.cache_write || 0}`;
    const breakdown = `in ${u.input || 0} · cache ${cacheTokens} · ` +
      `out ${u.output || 0} · reasoning ${u.reasoning || 0} · 总 ${total}`;
    table.append(h("tr", {},
      h("td", { class: "title-cell" },
        title,
        h("div", { class: "sess-sub muted", textContent: subParts.join(" · "), title: s.directory || "" })),
      h("td", { class: "num", textContent: fmtTokens(u.input || 0), title: String(u.input || 0) }),
      h("td", { class: "num", textContent: fmtTokens(u.output || 0), title: String(u.output || 0) }),
      h("td", { class: "num", textContent: fmtTokens(cacheTokens), title: cacheTitle }),
      h("td", { class: "num", textContent: fmtTokens(total), title: breakdown }),
      h("td", { class: "when muted", textContent: fmtWhen(s.time_updated) }),
    ));
  }
  if (!list.items.length) {
    const msg = filters.scope === "today" ? "今天还没有调用"
      : filters.scope === "7d" ? "近 7 天还没有调用" : "没有会话";
    table.append(h("tr", {}, h("td", { colspan: 6, class: "muted", textContent: msg })));
  }

  app.replaceChildren(head, bar, table, pager(list.total, filters.offset, (o) => { filters.offset = o; renderList(); }));
}

function details(cls, summary, body) {
  const d = h("details", { class: cls });
  d.append(h("summary", { textContent: summary }), body);
  return d;
}

function codeBlock(text) {
  return h("pre", { class: "code", textContent: text });
}

function truncated(text, max = 65536) {
  if (text.length <= max) return codeBlock(text);
  const wrap = h("div");
  wrap.append(
    codeBlock(text.slice(0, max)),
    h("button", { textContent: `show all (${text.length} bytes)`, onclick: () => wrap.replaceChildren(codeBlock(text)) }),
  );
  return wrap;
}

// toolOutput flattens a tool result for display: v1 keeps plain text in
// state.output; v2 stores an array of content parts in state.content — join
// their text, falling back to JSON for non-text parts.
function toolOutput(st) {
  if (typeof st.output === "string") return st.output;
  if (st.output != null) return JSON.stringify(st.output, null, 2);
  const c = st.content;
  if (c == null) return "";
  if (typeof c === "string") return c;
  if (Array.isArray(c)) {
    const texts = c.filter((p) => p.type === "text").map((p) => p.text);
    if (texts.length) return texts.join("\n");
  }
  return JSON.stringify(c, null, 2);
}

function renderTool(p) {
  const st = p.state ?? {};
  const status = st.status ?? "other";
  const statusClass = status === "completed" ? "st-completed"
    : status === "running" ? "st-running"
    : status === "failed" || status === "error" ? "st-failed" : "";
  const label = `${status} · ${p.name ?? p.tool ?? "tool"}${st.title ? " · " + st.title : ""}`;
  const body = h("div", { class: "tool-body" });
  if (st.input != null) {
    body.append(h("div", { class: "sec-label", textContent: "input" }),
      truncated(typeof st.input === "string" ? st.input : JSON.stringify(st.input, null, 2)));
  }
  const out = toolOutput(st);
  if (out.trim()) {
    body.append(h("div", { class: "sec-label", textContent: "output" }), truncated(out));
  } else if (st.metadata && Object.keys(st.metadata).length) {
    body.append(h("div", { class: "sec-label", textContent: "metadata" }),
      codeBlock(JSON.stringify(st.metadata, null, 2)));
  }
  return details("tool " + statusClass, label, body);
}

function renderPart(p) {
  switch (p.type) {
    case "text":
      return p.text ? h("div", { class: "text", textContent: p.text }) : null;
    case "reasoning":
      return p.text ? h("div", { class: "behave" },
        details("reasoning", "thinking", h("div", { class: "text", textContent: p.text }))) : null;
    case "tool":
      return h("div", { class: "behave" }, renderTool(p));
    case "patch":
      return h("div", { class: "behave chips" },
        ...(p.files ?? []).map((f) => h("span", { class: "chip patch", textContent: "Δ " + f })));
    case "file":
      return h("div", { class: "chips" }, h("span", { class: "chip", textContent: "📄 " + (p.filename ?? p.url ?? "file") }));
    case "compaction":
      // v1 marks compaction inside the message's parts (no summary text —
      // the marker is the whole payload).
      return h("div", { class: "behave compaction-mark",
        textContent: "📦 compaction" + (p.auto ? " · auto" : "") });
    default:
      return null;
  }
}

// renderCompaction is a v2 top-level compaction row: the context was
// summarized here; the summary text folds into the details.
function renderCompaction(m) {
  const d = m.data || {};
  const box = h("div", { class: "msg compaction" });
  box.dataset.mid = m.id;
  const label = `📦 compaction${d.reason ? " · " + d.reason : ""}`;
  const body = d.summary
    ? h("pre", { class: "code", textContent: d.summary })
    : h("div", { class: "text muted", textContent: "(no summary)" });
  box.append(h("div", { class: "msg-role", textContent: "compaction" }),
    details("compaction", label, body));
  return box;
}

function renderMessage(m, sessionId, index, nav) {
  // v1 keeps the role in data ($.role); v2 has no role in data — the API
  // normalizes it from the row's type column.
  const role = m.role || (m.data && m.data.role) || "?";
  if (role === "compaction") return renderCompaction(m);
  const box = h("div", { class: "msg " + role });
  const head = h("div", { class: "msg-role", textContent: role });
  const modelID = (m.data && (m.data.modelID || (m.data.model && m.data.model.id))) || "";
  if (modelID) head.textContent += " · " + modelID;
  box.dataset.mid = m.id;
  box.dataset.index = String(index);
  box.append(head);
  if (role === "assistant") {
    const { row, holder } = callMeta(m, sessionId, index, nav);
    box.append(row, holder);
  }
  for (const p of m.parts ?? []) {
    const el = renderPart(p);
    if (el) box.append(el);
  }
  if (role === "user") {
    // v2 user messages carry text/files at the top level instead of parts.
    const d = m.data || {};
    if (d.text) box.append(h("div", { class: "text", textContent: d.text }));
    if ((d.files ?? []).length) {
      const chips = h("div", { class: "chips" });
      for (const f of d.files) {
        chips.append(h("span", { class: "chip", title: (f.source && f.source.uri) || "",
          textContent: "📄 " + (f.name || (f.source && f.source.uri) || "file") }));
      }
      box.append(chips);
    }
  }
  const hasPart = (m.parts ?? []).some((p) =>
    ["text", "reasoning", "tool", "patch", "file", "compaction"].includes(p.type));
  const hasTopLevel = role === "user" && (((m.data || {}).text) || ((m.data || {}).files ?? []).length);
  if (!hasPart && !hasTopLevel) {
    box.append(h("div", { class: "text muted", textContent: "(no renderable content)" }));
  }
  return box;
}

function renderTodos(todos) {
  if (!todos?.length) return null;
  const done = todos.filter((t) => t.status === "completed").length;
  const box = details("todos", `todos (${done}/${todos.length})`, h("div"));
  for (const t of todos) {
    const mark = t.status === "completed" ? "✓" : t.status === "in_progress" ? "◐" : "○";
    box.lastChild.append(h("div", { class: "todo " + t.status, textContent: `${mark} ${t.content}` }));
  }
  return box;
}

// ---- per-call strip (system prompt of the paired LLM request) ----

function renderPromptSegments(segments) {
  const wrap = h("div", { class: "prompt-segs" });
  for (const seg of segments) {
    wrap.append(details("prompt-seg", `${seg.label} · ${fmtBytes(seg.bytes)}`,
      h("pre", { class: "code", textContent: seg.text })));
  }
  return wrap;
}

// loadSegments caches the classified system prompt of one log record; the
// segment endpoint stays the single source of truth (no re-parsing here).
async function loadSegments(sessionId, log) {
  const key = sessionId + ":" + log.index;
  if (!segCache.has(key)) {
    segCache.set(key, await api(`/api/llm-logs/${log.index}?session=${sessionId}`));
  }
  return segCache.get(key);
}

async function fetchRequest(sessionId, mid) {
  if (!reqCache.has(mid)) {
    reqCache.set(mid, await api(`/api/sessions/${sessionId}/request/${mid}`));
  }
  return reqCache.get(mid);
}

// buildRequestPanel renders one request snapshot: the messages the model
// received (inferred from local rows, labeled 推定重建) plus the real billed
// tokens and the paired system prompt.
async function buildRequestPanel(sessionId, mid, opts = {}, preloaded) {
  const snap = preloaded || await fetchRequest(sessionId, mid);
  const a = snap.actual || {};
  const box = h("div", { class: "req" });
  box.append(h("div", { class: "req-head" },
    h("span", { class: "req-title", textContent: "📤 本次请求（推定重建）" }),
    h("span", { class: "muted", textContent:
      `实际计费 in ${fmtTokens(a.input || 0)} · cache ${fmtTokens((a.cache_read || 0) + (a.cache_write || 0))} · out ${fmtTokens(a.output || 0)}` })));

  if (snap.cache_miss) {
    box.append(h("p", { class: "req-warn", textContent: snap.index <= 1
      ? "首次调用：没有历史可命中缓存，系统提示按全价计费"
      : "⚠ 本次缓存未命中（常见于中途切换模型/provider）" }));
  }

  const hist = snap.history || { count: 0, bytes: 0, items: [] };
  box.append(h("div", { class: "req-sec", textContent:
    `历史 ${hist.count} 条 · ${fmtBytes(hist.bytes)}${opts.jump ? "（点击行跳到该消息）" : ""}` }));
  if (!(hist.items || []).length) {
    box.append(h("div", { class: "req-empty", textContent: "（第一条消息：模型只收到系统提示 + 本条输入）" }));
  } else {
    const list = h("div", { class: "req-hist" });
    for (const it of hist.items) {
      const row = h("div", { class: "req-row" + (opts.jump ? " jump" : "") },
        h("span", { class: "req-idx", textContent: "#" + it.index }),
        h("span", { class: "req-role " + it.role, textContent: it.role }),
        h("span", { class: "req-sum", textContent: it.summary, title: it.summary }),
        h("span", { class: "req-bytes", textContent: fmtBytes(it.bytes) }));
      if (opts.jump) row.onclick = () => opts.jump(it.index, it.id);
      list.append(row);
    }
    box.append(list);
  }

  if (snap.llm_log) {
    box.append(h("div", { class: "req-sec", textContent: `系统提示 ${fmtBytes(snap.llm_log.bytes)}` }));
    const holder = h("div", { class: "muted", textContent: "loading…" });
    box.append(holder);
    try {
      const full = await loadSegments(sessionId, snap.llm_log);
      holder.replaceWith(renderPromptSegments(full.segments));
    } catch {
      holder.textContent = "系统提示不可用（日志缺失）";
    }
  }
  return box;
}

// callMeta is the "⚡ 本次调用" strip on an assistant message: true context
// (input + cache), the request snapshot, the standalone system prompt, and a
// jump into the step view. Pairing is a time-order inference done server-side.
function callMeta(m, sessionId, index, nav) {
  const t = m.data && m.data.tokens;
  const row = h("div", { class: "call-meta" });
  if (t) {
    const cacheR = (t.cache && t.cache.read) || 0;
    const cacheW = (t.cache && t.cache.write) || 0;
    row.append(h("span", { class: "muted",
      title: `真实上下文 = input ${fmtTokens(t.input)} + cache ${fmtTokens(cacheR + cacheW)}`,
      textContent: `⚡ in ${fmtTokens(t.input + cacheR + cacheW)} · out ${fmtTokens(t.output || 0)}` }));
  }

  const reqHolder = h("div");
  const reqBtn = h("button", { class: "prompt-btn",
    title: "这一次请求发给模型的系统提示 + 历史消息清单（推定重建）",
    textContent: "📤 本次请求" });
  reqBtn.onclick = async () => {
    if (reqHolder.firstChild) { reqHolder.replaceChildren(); return; }
    reqHolder.append(h("p", { class: "muted", textContent: "loading…" }));
    try {
      reqHolder.replaceChildren(await buildRequestPanel(sessionId, m.id, { jump: nav.jump }));
    } catch (e) {
      reqHolder.replaceChildren(h("p", { class: "err", textContent: String(e.message || e) }));
    }
  };
  row.append(reqBtn);

  const sysHolder = h("div");
  if (m.llm_log) {
    const btn = h("button", { class: "prompt-btn",
      title: "本次调用的系统提示（按时间就近关联自 opencode 日志）",
      textContent: `📜 系统提示 ${fmtBytes(m.llm_log.bytes)}` });
    btn.onclick = async () => {
      if (sysHolder.firstChild) { sysHolder.replaceChildren(); return; }
      sysHolder.append(h("p", { class: "muted", textContent: "loading…" }));
      try {
        const full = await loadSegments(sessionId, m.llm_log);
        sysHolder.replaceChildren(renderPromptSegments(full.segments));
      } catch (e) {
        sysHolder.replaceChildren(h("p", { class: "err", textContent: String(e.message || e) }));
      }
    };
    row.append(btn);
  }

  const stepBtn = h("button", { class: "prompt-btn",
    title: "在单步视图里看这次调用", textContent: "🔍 单步" });
  stepBtn.onclick = () => nav.toStep(index);
  row.append(stepBtn);

  const holder = h("div");
  holder.append(reqHolder, sysHolder);
  return { row, holder };
}

// ---- context composition panel ----

// True context carried by a turn. tokens.input excludes cached prefix
// (Anthropic-style); cache_read/write hold the rest. For providers reporting
// no cache the sum degenerates to input.
function ctxTokens(t) { return t.input + (t.cache_read || 0) + (t.cache_write || 0); }

// tokenCurve draws the true context (input + cache) per assistant turn as a
// stretched SVG; every dot jumps to its message, compaction turns are amber
// vertical markers.
function tokenCurve(tokens, compactions, jump) {
  const NS = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(NS, "svg");
  svg.setAttribute("class", "ctx-curve");
  svg.setAttribute("viewBox", "0 0 600 120");
  svg.setAttribute("preserveAspectRatio", "none");
  const maxIn = Math.max(...tokens.map(ctxTokens), 1);
  const lastIdx = tokens[tokens.length - 1].index;
  const x = (idx) => (lastIdx ? 6 + (idx / lastIdx) * 588 : 300);
  const y = (v) => 112 - (v / maxIn) * 104;
  const poly = document.createElementNS(NS, "polyline");
  poly.setAttribute("points", tokens.map((t) => `${x(t.index).toFixed(1)},${y(ctxTokens(t)).toFixed(1)}`).join(" "));
  svg.append(poly);
  for (const c of compactions) {
    const line = document.createElementNS(NS, "line");
    const cx = x(Math.min(c.index, lastIdx));
    line.setAttribute("x1", cx); line.setAttribute("x2", cx);
    line.setAttribute("y1", 8); line.setAttribute("y2", 112);
    line.setAttribute("class", "compaction");
    const title = document.createElementNS(NS, "title");
    title.textContent = `compaction @ msg #${c.index}`;
    line.append(title);
    svg.append(line);
  }
  for (const t of tokens) {
    const dot = document.createElementNS(NS, "circle");
    dot.setAttribute("cx", x(t.index).toFixed(1));
    dot.setAttribute("cy", y(ctxTokens(t)).toFixed(1));
    dot.setAttribute("r", 3);
    const title = document.createElementNS(NS, "title");
    title.textContent = `#${t.index} · ctx ${fmtTokens(ctxTokens(t))}（in ${fmtTokens(t.input)} + cache ${fmtTokens((t.cache_read || 0) + (t.cache_write || 0))}）`;
    dot.append(title);
    dot.addEventListener("click", () => jump(Math.floor(t.index / PAGE), t.mid));
    svg.append(dot);
  }
  return svg;
}

// Memory-health panel: index shape, this session's read/write timeline, lint
// findings, and a compact context-efficiency summary. Lint is deterministic
// (the same Go rules as memory-lint), not an LLM judgment.
function renderMemoryPanel(stats, jump) {
  const box = h("div", { class: "ctx mem" });
  const sm = stats.summary || {};
  const lint = stats.lint || [];
  const docs = stats.docs || {};
  const errors = lint.filter((i) => i.severity === "error");
  const warnings = lint.filter((i) => i.severity === "warning");
  const count = (code) => lint.filter((i) => i.code === code).length;

  box.append(h("div", { class: "ctx-head" },
    h("span", { class: "ctx-title", textContent: "memory health" }),
    h("span", { class: "muted", textContent: stats.found
      ? `${stats.path} · ${fmtBytes(stats.size)} · ${stats.entries} 条 · 读 ${sm.read_count || 0} 次/${fmtBytes(sm.read_bytes || 0)} · 文档 ${docs.linked || 0}/${docs.total || 0}`
      : "MEMORY.md 未找到（目录可能已漂移）" })));

  const badges = h("div", { class: "mem-badges" });
  const badge = (text, cls) => badges.append(h("span", { class: "mem-badge " + (cls || ""), textContent: text }));
  badge(`entries ${stats.entries || 0}`);
  badge(`read-ahead ${sm.read_ahead ? "yes" : "no"}`, sm.read_ahead ? "ok" : "");
  badge(`write-back ${sm.mem_writes || 0} · doc ${sm.doc_writes || 0}`);
  badge(`errors ${errors.length}`, errors.length ? "err" : "ok");
  badge(`warnings ${warnings.length}`, warnings.length ? "warn" : "ok");
  badge(`dead ${count("dead_link")}`, count("dead_link") ? "err" : "ok");
  badge(`orphans ${docs.orphans || 0}`, docs.orphans ? "warn" : "ok");
  badge(`closed-in-tracking ${count("closed_in_tracking")}`, count("closed_in_tracking") ? "err" : "ok");
  box.append(badges);

  box.append(h("div", { class: "ctx-row muted", textContent:
    `context 当前 ${fmtTokens(sm.current_context || 0)} · 峰值 ${fmtTokens(sm.peak_context || 0)} · ` +
    `cache ${((sm.cache_hit_pct || 0)).toFixed(1)}% · 存储 ${fmtBytes(sm.stored_bytes || 0)} · ` +
    `工具输出 ${fmtBytes(sm.tool_output_bytes || 0)} · MEMORY 读/存储 ${(sm.memory_read_share_pct || 0).toFixed(2)}%` }));

  const stored = sm.stored_bytes || 0;
  if (stored) {
    const bar = h("div", { class: "ctx-bar", title: "存储字节近似，不是 token" });
    const seg = (bytes, color, label) => {
      const d = h("div", { title: `${label} ${fmtBytes(bytes)}` });
      d.style.width = ((bytes / stored) * 100).toFixed(1) + "%";
      d.style.background = color;
      bar.append(d);
    };
    const tool = Math.min(sm.tool_output_bytes || 0, stored);
    const reason = Math.min(sm.reasoning_bytes || 0, Math.max(0, stored - tool));
    seg(tool, "#4da3ff", "tool output");
    seg(reason, "#a78bfa", "reasoning");
    seg(Math.max(0, stored - tool - reason), "#7b838c", "other");
    box.append(bar);
  }

  if ((stats.events || []).length) {
    box.append(h("div", { class: "ctx-title", textContent: "memory events（点击跳到消息）" }));
    for (const ev of stats.events) {
      const page = Math.floor(ev.index / PAGE);
      const purpose = ev.purpose ? ` · ${ev.purpose}` : "";
      const row = h("div", { class: "ctx-row clickable", onclick: () => jump(page, null) },
        h("span", { textContent: `#${ev.index} ${ev.kind} ${ev.scope}` }),
        h("span", { class: "grow muted", textContent: `${ev.path}${purpose}` }),
        h("span", { textContent: ev.kind === "read" ? fmtBytes(ev.bytes) : "—" }));
      box.append(row);
    }
  }

  if (lint.length) {
    box.append(h("div", { class: "ctx-title", textContent: `lint issues（${errors.length} errors / ${warnings.length} warnings）` }));
    for (const issue of lint.slice(0, 30)) {
      const where = issue.path + (issue.line ? ":" + issue.line : "");
      box.append(h("div", { class: "ctx-row mem-issue " + issue.severity },
        h("span", { textContent: issue.severity }),
        h("span", { class: "grow", textContent: `${issue.code} · ${where}` }),
        h("span", { class: "muted", textContent: issue.message })));
    }
    if (lint.length > 30) box.append(h("div", { class: "ctx-row muted", textContent: `… +${lint.length - 30} more` }));
  } else if (stats.found) {
    box.append(h("div", { class: "ctx-row muted", textContent: "lint: no issues" }));
  }
  return box;
}

function renderContextPanel(stats, jump) {
  const box = h("div", { class: "ctx" });
  const tokens = stats.tokens;
  const last = tokens[tokens.length - 1];
  const peak = tokens.reduce((m, t) => Math.max(m, ctxTokens(t)), 0);
  const totalBytes = stats.types.reduce((a, t) => a + t.bytes, 0);
  box.append(h("div", { class: "ctx-head" },
    h("span", { class: "ctx-title", textContent: "context composition" }),
    h("span", { class: "muted", textContent:
      `上下文（最后轮 input+cache） ${fmtTokens(last ? ctxTokens(last) : 0)} · 峰值 ${fmtTokens(peak)} · ${tokens.length} 轮 · ` +
      `存储 ${fmtBytes(totalBytes)}` +
      (stats.compactions.length ? ` · compaction ×${stats.compactions.length}` : "") })));
  if (tokens.length > 1) box.append(tokenCurve(tokens, stats.compactions, jump));

  const bar = h("div", { class: "ctx-bar" });
  for (const t of stats.types) {
    const seg = h("div", { title: `${t.type} ${fmtBytes(t.bytes)}` });
    seg.style.width = (totalBytes ? (t.bytes / totalBytes) * 100 : 0) + "%";
    seg.style.background = typeColor(t.type);
    bar.append(seg);
  }
  box.append(bar);
  const legend = h("div");
  for (const t of stats.types) {
    legend.append(h("div", { class: "ctx-row" },
      h("span", { class: "swatch" }),
      h("span", { class: "grow", textContent: t.type }),
      h("span", { class: "muted", textContent:
        `×${t.count} · ${fmtBytes(t.bytes)} · ${totalBytes ? ((t.bytes / totalBytes) * 100).toFixed(1) : "0"}%` })));
    legend.lastChild.firstChild.style.background = typeColor(t.type);
  }
  box.append(legend);

  if (stats.top_parts.length) {
    box.append(h("div", { class: "ctx-title", textContent: "largest parts（点击跳到消息）" }));
    for (const p of stats.top_parts) {
      const page = Math.floor(p.index / PAGE);
      const row = h("div", { class: "ctx-row clickable",
        onclick: () => jump(page, p.mid) },
        h("span", { textContent: `${fmtBytes(p.bytes)} · ${p.tool || p.type}` }),
        h("span", { class: "grow muted", textContent: p.title || "" }));
      row.dataset.page = String(page);
      box.append(row);
    }
  }
  if (stats.tools.length) {
    const tbl = h("table", { class: "ctx-tools" },
      h("tr", {},
        h("th", { textContent: "tool" }), h("th", { textContent: "calls" }),
        h("th", { textContent: "input" }), h("th", { textContent: "output" }),
        h("th", { textContent: "metadata" })));
    for (const t of stats.tools) {
      tbl.append(h("tr", {},
        h("td", { textContent: t.tool }), h("td", { textContent: String(t.count) }),
        h("td", { textContent: fmtBytes(t.input_bytes) }),
        h("td", { textContent: fmtBytes(t.output_bytes) }),
        h("td", { textContent: fmtBytes(t.metadata_bytes) })));
    }
    box.append(tbl);
  }
  return box;
}
// renderHead is shared by the three views: title, session meta, actions.
function renderHead(s, actions) {
  return h("div", { class: "session-head" },
    h("h2", { textContent: s.title || "(untitled)" }),
    h("div", { class: "muted", textContent:
      `${s.directory} · ${s.model_id || "—"}${s.provider_id ? "@" + s.provider_id : ""} · ${s.agent || "—"} · ` +
      `cost ${s.cost ? "$" + s.cost.toFixed(4) : "0"} · tok in ${fmtTokens(s.tokens_input)} / out ${fmtTokens(s.tokens_output)} · ` +
      `${fmtTime(s.time_created)} → ${fmtTime(s.time_updated)}` }),
    h("div", { class: "actions" }, ...actions));
}

// sessionActions is the rename/delete pair common to all views. Rename
// re-renders the current view (hash unchanged); delete returns to the list.
// Read-only sources (agy) hide mutating actions.
function sessionActions(id, s) {
  if (s.source === "agy") return [];
  const rename = h("button", { textContent: "✏ rename" });
  rename.onclick = async () => {
    const title = prompt("new title:", s.title || "");
    if (title == null) return;
    await api("/api/sessions/" + id, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ title }),
    }).catch(showErr);
    reloadCurrent();
  };
  const del = h("button", { class: "danger", textContent: "🗑 delete" });
  del.onclick = async () => {
    if (!confirm(`delete "${s.title}" and all its messages? this cannot be undone.`)) return;
    await api("/api/sessions/" + id, { method: "DELETE" }).catch(showErr);
    location.hash = "#/";
  };
  return [rename, del];
}

function reloadCurrent() {
  const r = parseSessionHash();
  if (!r) { renderList().catch(showErr); return; }
  renderDetail(r.id, r.o, undefined, r.view, r.at).catch(showErr);
}

function renderPartList(parts) {
  const box = h("div");
  for (const p of parts || []) {
    const el = renderPart(p);
    if (el) box.append(el);
  }
  if (!box.firstChild) box.append(h("div", { class: "text muted", textContent: "(无返回内容)" }));
  return box;
}

// renderThreadView is the default view: the existing thread plus the per-call
// request/step entries. The timeline lives in the report view, one button away.
async function renderThreadView(id, s, todos, givenOffset, scrollMid) {
  const offset = givenOffset ?? 0;
  const msgs = await api(`/api/sessions/${id}/messages?limit=${PAGE}&offset=${offset}`);
  const pages = Math.max(1, Math.ceil(msgs.total / PAGE));

  // jump takes a conversation message index (turn.index / history item index).
  // Existing context-panel callbacks pass a page index to move(), so they stay
  // separate from this function.
  const jump = (index, mid) => {
    const page = Math.max(0, Math.min(pages - 1, Math.floor(index / PAGE)));
    if (page === Math.floor(offset / PAGE)) { scrollToMid(mid); return; }
    pendingMid = mid;
    pendingScrollTop = false;
    location.hash = sessionHref(id, { o: page * PAGE });
  };
  const toStep = (index) => { location.hash = sessionHref(id, { view: "step", at: index }); };
  const move = (o, mid) => {
    const target = Math.max(0, Math.min((pages - 1) * PAGE, o));
    if (target === offset) { scrollToMid(mid); return; }
    pendingMid = mid ?? null;
    pendingScrollTop = mid == null;
    location.hash = sessionHref(id, { o: target });
  };

  const ctxBox = h("div");
  const toggleCtx = async () => {
    if (ctxBox.firstChild) { ctxBox.replaceChildren(); return; }
    ctxBtn.disabled = true;
    try {
      const stats = await api(`/api/sessions/${id}/context-stats`);
      ctxBox.replaceChildren(renderContextPanel(stats, (page, mid) => move(page * PAGE, mid)));
    } catch (e) {
      ctxBox.replaceChildren(h("p", { class: "err", textContent: String(e.message || e) }));
    }
    ctxBtn.disabled = false;
  };
  const ctxBtn = h("button", { textContent: "📊 context", onclick: toggleCtx });

  const memBox = h("div");
  const toggleMem = async () => {
    if (memBox.firstChild) { memBox.replaceChildren(); return; }
    memBtn.disabled = true;
    try {
      const stats = await api(`/api/sessions/${id}/memory-stats`);
      memBox.replaceChildren(renderMemoryPanel(stats, (page, mid) => move(page * PAGE, mid)));
    } catch (e) {
      memBox.replaceChildren(h("p", { class: "err", textContent: String(e.message || e) }));
    }
    memBtn.disabled = false;
  };
  const memBtn = h("button", { textContent: "🧠 memory", onclick: toggleMem });

  const tlBtn = h("button", { textContent: "🧭 时间线", title: "打开报告视图（按轮汇总）" });
  tlBtn.onclick = () => { location.hash = sessionHref(id, { o: offset, view: "report" }); };

  const head = renderHead(s, [tlBtn, ctxBtn, memBtn, ...sessionActions(id, s)]);

  const thread = h("div");
  msgs.items.forEach((m, i) => thread.append(renderMessage(m, id, offset + i, { jump, toStep })));
  if (!msgs.items.length) thread.append(h("p", { class: "muted", textContent: "no messages" }));

  const nav = threadNav(msgs.total, offset, move, jump);
  const rail = threadRail(msgs.total, offset, move, jump);
  app.classList.add("thread-nav-on");
  const nodes = [head, ctxBox, memBox, renderTodos(todos), thread, nav.el, rail.el, rail.tip];
  app.replaceChildren(...nodes.filter(Boolean));
  threadNavState = { total: msgs.total, offset, move };

  // Turn data is an enhancement: do not block the first paint on it.
  loadTimeline(id).then((tl) => {
    if (!tl || !nav.el.isConnected || !rail.el.isConnected) return;
    const turns = tl.turns || [];
    nav.setTurns(turns);
    rail.setTurns(turns);
  });

  if (pendingMid) {
    scrollToMid(pendingMid);
    pendingMid = null;
    pendingScrollTop = false;
  } else if (pendingScrollTop) {
    window.scrollTo(0, 0);
    pendingScrollTop = false;
  } else {
    scrollToMid(scrollMid);
  }
}

// renderStepView is the focused "one call" mode: step index on the left,
// request/response columns on the right.
async function renderStepView(id, s, at) {
  threadNavState = null;
  app.classList.remove("thread-nav-on");
  const tl = await api(`/api/sessions/${id}/timeline`);
  if (!(tl.steps || []).length) {
    app.replaceChildren(renderHead(s, sessionActions(id, s)),
      h("p", { class: "muted", textContent: "这个会话没有 assistant 步骤" }));
    return;
  }
  const cur = tl.steps.find((x) => x.index === at) || tl.steps[0];
  const snap = await fetchRequest(id, cur.id);
  const reqBox = await buildRequestPanel(id, cur.id, {}, snap);

  const list = h("div", { class: "dbg-steps" });
  list.append(h("div", { class: "dbg-steps-head", textContent: `步骤（${tl.steps.length}）` }));
  for (const st of tl.steps) {
    list.append(h("div", { class: "dbg-step" + (st.index === cur.index ? " cur" : ""),
      onclick: () => { location.hash = sessionHref(id, { view: "step", at: st.index }); } },
      h("span", { class: "n", textContent: "#" + st.index }),
      h("span", { class: "muted", textContent: "T" + st.turn }),
      h("span", { textContent: (st.tools || []).length + "工具" }),
      h("span", { class: "ctx", textContent: fmtTokens(st.context || 0) })));
  }

  const back = h("button", { textContent: "← 回到对话" });
  back.onclick = () => {
    pendingMid = cur.id;
    location.hash = sessionHref(id, { o: Math.floor(cur.index / PAGE) * PAGE });
  };

  const left = h("div", { class: "dbg-col" },
    h("div", { class: "dbg-col-head", textContent: `第 ${cur.index} 步 · 发出去的请求` }),
    reqBox);
  const right = h("div", { class: "dbg-col" },
    h("div", { class: "dbg-col-head", textContent: "模型返回" }),
    h("div", { class: "dbg-meta muted", textContent:
      `finish: ${snap.actual.finish || "—"} · out ${fmtTokens(snap.actual.output || 0)}` }),
    renderPartList(snap.response));

  app.replaceChildren(
    renderHead(s, [back, ...sessionActions(id, s)]),
    h("div", { class: "dbg" }, list, h("div", { class: "dbg-stack" }, left, right)));
  const active = list.querySelector(".dbg-step.cur");
  if (active) list.scrollTop = Math.max(0, active.offsetTop - list.clientHeight / 2);
}

// renderReportView is the review mode: one card per turn, step chain folded.
async function renderReportView(id, s) {
  threadNavState = null;
  app.classList.remove("thread-nav-on");
  const tl = await api(`/api/sessions/${id}/timeline`);
  const anchor = parseSessionHash()?.o ?? 0;
  const open = new Set();
  const t = tl.totals || {};

  const grid = h("div", { class: "rep" });
  const draw = () => {
    const y = window.scrollY;
    grid.replaceChildren(...(tl.turns || []).map((turn, k) => card(turn, k)));
    window.scrollTo(0, y);
  };

  function card(turn, k) {
    const box = h("div", { class: "rep-card" + (open.has(k) ? " open" : "") });
    box.onclick = (e) => {
      if (e.target.closest(".rep-chain")) return; // clicks inside the chain must not collapse
      open.has(k) ? open.delete(k) : open.add(k);
      draw();
    };
    const toolCount = Object.values(turn.tools || {}).reduce((a, b) => a + b, 0);
    box.append(
      h("h3", { textContent: `#${k} ${turn.text || "(no text)"}` }),
      h("div", { class: "rep-meta" },
        h("span", { textContent: `${turn.steps} 步` }),
        h("span", { textContent: `${toolCount} 次工具` }),
        h("span", { textContent: turn.tools && Object.keys(turn.tools).length
          ? Object.entries(turn.tools).sort((a, b) => b[1] - a[1]).slice(0, 3).map(([n, c]) => n + "×" + c).join(" ")
          : "无工具" }),
        h("span", { textContent: turn.context ? "ctx " + fmtTokens(turn.context) : "—" })),
      h("div", { class: "rep-answer", textContent: turn.answer || "（本轮无文字回复）" }),
      h("button", { class: "prompt-btn", textContent: open.has(k) ? "收起步骤链" : "展开步骤链" }));

    if (open.has(k)) {
      const chain = h("div", { class: "rep-chain" });
      for (const st of (tl.steps || []).filter((x) => x.turn === k)) {
        chain.append(h("div", { class: "rep-chain-row",
          onclick: (e) => {
            e.stopPropagation();
            location.hash = sessionHref(id, { view: "step", at: st.index });
          } },
          h("span", { class: "n", textContent: "#" + st.index }),
          h("span", { class: "muted", textContent: `发 ${st.index} 条` }),
          h("span", { class: "muted", textContent: (st.tools || []).join(" ") || "纯文字" }),
          h("span", { class: "req-bytes", textContent: fmtTokens(st.context || 0) })));
      }
      if (!chain.firstChild) chain.append(h("div", { class: "muted", textContent: "（本轮无步骤）" }));
      box.append(chain);
    }
    return box;
  }

  const back = h("button", { textContent: "← 回到对话" });
  back.onclick = () => { location.hash = sessionHref(id, { o: anchor }); };

  app.replaceChildren(
    renderHead(s, [back, ...sessionActions(id, s)]),
    h("div", { class: "ctx-row rep-totals" },
      h("span", { class: "ctx-title", textContent: "总览" }),
      h("span", { textContent: `${t.turns || 0} 问 / ${t.steps || 0} 步 / ${t.tool_calls || 0} 次工具` }),
      h("span", { class: "muted", textContent: `峰值 ${fmtTokens(t.peak_context || 0)} tokens` }),
      h("span", { class: "muted", textContent: `账单 ${fmtTokens(t.billed_tokens || 0)} tokens` }),
      h("span", { class: "muted", textContent: `$${(t.cost || 0).toFixed(4)}` })),
    grid);
  draw();
}

async function renderDetail(id, givenOffset, scrollMid, givenView, givenAt) {
  app.classList.add("detail");
  app.classList.remove("thread-nav-on");
  threadNavState = null;
  app.replaceChildren(h("p", { class: "muted", textContent: "loading…" }));
  const detail = await api("/api/sessions/" + id);
  const s = detail.session;
  const view = VIEWS[givenView] ? givenView : "thread";
  if (view === "step") return renderStepView(id, s, givenAt);
  if (view === "report") return renderReportView(id, s);
  return renderThreadView(id, s, detail.todos, givenOffset, scrollMid);
}

function scrollToMid(mid) {
  if (mid == null) return;
  const el = app.querySelector(`[data-mid="${CSS.escape(mid)}"]`);
  if (!el) return;
  el.scrollIntoView({ block: "start" });
  el.classList.add("flash");
  setTimeout(() => el.classList.remove("flash"), 1500);
}

// Keyboard paging only applies while the thread view is mounted; inputs and
// selects keep their native key handling.
document.addEventListener("keydown", (e) => {
  if (!threadNavState || isTypingTarget(e.target)) return;
  if (e.ctrlKey || e.metaKey || e.altKey) return;
  const pages = Math.max(1, Math.ceil(threadNavState.total / PAGE));
  if (e.code === "BracketLeft") {
    e.preventDefault();
    threadNavState.move(e.shiftKey ? 0 : Math.max(0, threadNavState.offset - PAGE));
  } else if (e.code === "BracketRight") {
    e.preventDefault();
    threadNavState.move(e.shiftKey
      ? (pages - 1) * PAGE
      : Math.min((pages - 1) * PAGE, threadNavState.offset + PAGE));
  }
});

// A rail tooltip is fixed-position; hide it if the page scrolls underneath it.
window.addEventListener("scroll", () => {
  for (const el of document.querySelectorAll(".rail-tip")) el.style.display = "none";
}, { passive: true });

function route() {
  const r = parseSessionHash();
  if (r) {
    const key = `${r.id}|${r.o}|${r.view}|${r.at ?? ""}`;
    if (route.last === key) return;
    route.last = key;
    renderDetail(r.id, r.o, undefined, r.view, r.at).catch(showErr);
  } else {
    route.last = "";
    renderList().catch(showErr);
  }
}

window.addEventListener("hashchange", route);
route();
