"use strict";
// The agent's log: what the agent of the imece app does, live. Text from the
// server (task titles, the agent's text, tool output) goes into the page as
// text nodes only.
(function () {
  const API = "/launcher/v1";
  const TOKEN_KEY = "imece-launcher-token"; // the launcher's: one token for its pages
  const MAX = 5000;
  const KINDS = ["agent", "tool", "output", "result", "info", "error"];
  let token = "";

  function loadToken() {
    const params = new URLSearchParams(location.search);
    const fromUrl = params.get("token");
    if (fromUrl) {
      token = fromUrl;
      try { sessionStorage.setItem(TOKEN_KEY, fromUrl); } catch (e) { /* kept in memory only */ }
      params.delete("token");
      const rest = params.toString();
      history.replaceState(null, "", location.pathname + (rest ? "?" + rest : "") + location.hash);
      return;
    }
    try { token = sessionStorage.getItem(TOKEN_KEY) || ""; } catch (e) { token = ""; }
  }

  async function api(method, path, body) {
    const hasBody = body !== undefined;
    const headers = { Authorization: "Bearer " + token };
    if (hasBody) headers["Content-Type"] = "application/json";
    const resp = await fetch(API + path, { method: method, cache: "no-store", headers: headers, body: hasBody ? JSON.stringify(body) : undefined });
    const text = await resp.text();
    let data = null;
    try { data = text ? JSON.parse(text) : null; } catch (e) { data = null; }
    if (!resp.ok) {
      const err = new Error((data && data.error) || resp.statusText || "request failed");
      err.status = resp.status;
      throw err;
    }
    return data;
  }

  function h(tag, props) {
    const el = document.createElement(tag);
    for (const [k, v] of Object.entries(props || {})) {
      if (v === null || v === undefined || v === false) continue;
      if (k === "class") el.className = v;
      else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
      else if (k in el) el[k] = v;
      else el.setAttribute(k, v);
    }
    for (const kid of Array.prototype.slice.call(arguments, 2).flat(Infinity)) {
      if (kid === null || kid === undefined || kid === false) continue;
      el.append(kid instanceof Node ? kid : String(kid));
    }
    return el;
  }

  let toastTimer = 0;
  function toast(msg, ok) {
    const t = document.getElementById("toast");
    t.textContent = msg;
    t.className = "show" + (ok ? " ok" : "");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { t.className = ""; }, ok ? 3000 : 8000);
  }

  // ---------- state ----------

  const entries = [];     // every entry the page has, oldest first
  let seq = 0;            // the last sequence number fetched
  let agent = null;       // the agent's state, from the last answer
  let lost = false;       // the launcher does not answer
  const show = { kinds: new Set(KINDS), task: "", text: "", follow: true, from: 0 };
  const tasks = new Map(); // task id -> title, from the "Took task" lines

  function matches(e) {
    if (e.seq <= show.from || !show.kinds.has(e.kind)) return false;
    if (show.task && e.task !== show.task) return false;
    return !show.text || e.text.toLowerCase().indexOf(show.text) >= 0 || (e.task || "").indexOf(show.text) >= 0;
  }

  // ---------- the page ----------

  const el = {};

  function clock(ms) {
    const d = new Date(ms);
    return [d.getHours(), d.getMinutes(), d.getSeconds()].map(function (n) { return String(n).padStart(2, "0"); }).join(":");
  }

  function minutes(ms) {
    const m = Math.floor(ms / 60000);
    return m < 1 ? "less than a minute" : m === 1 ? "1 minute" : m + " minutes";
  }

  function row(e) {
    return h("div", { class: "entry k-" + e.kind },
      h("span", { class: "t", title: new Date(e.time).toLocaleString() }, clock(e.time)),
      h("span", { class: "task", title: e.task ? (tasks.get(e.task) || e.task) : "" }, e.task || ""),
      h("span", { class: "kind" }, e.kind),
      h("span", { class: "text" }, e.text));
  }

  function emptyLine() {
    if (!token) return "This page needs its token. Open it from the imece app.";
    if (!entries.length) return "No entries yet. Start the agent; what it does shows here.";
    return "No entry matches the filters.";
  }

  function fillLog() {
    const shown = entries.filter(matches);
    if (shown.length) el.log.replaceChildren.apply(el.log, shown.map(row));
    else el.log.replaceChildren(h("div", { class: "empty muted" }, emptyLine()));
    el.count.textContent = shown.length + " of " + entries.length + " entries shown";
    if (show.follow) el.log.scrollTop = el.log.scrollHeight;
  }

  function addEntries(list) {
    let added = 0;
    for (const e of list) {
      if (e.seq <= seq) continue;
      seq = e.seq;
      entries.push(e);
      const m = /^Took task (\S+), attempt \d+: (.*)$/.exec(e.text);
      if (m) tasks.set(m[1], m[2]);
      if (matches(e)) {
        if (!el.log.querySelector(".entry")) el.log.replaceChildren();
        el.log.append(row(e));
        added++;
      }
    }
    if (entries.length > MAX) {
      entries.splice(0, entries.length - MAX);
      fillLog();
      return;
    }
    if (added) {
      el.count.textContent = el.log.querySelectorAll(".entry").length + " of " + entries.length + " entries shown";
      if (show.follow) el.log.scrollTop = el.log.scrollHeight;
    }
  }

  function statusLine() {
    if (lost) return [h("span", { class: "dot bad" }), h("span", null, "The imece app does not answer.")];
    if (!agent) return [h("span", { class: "dot" }), h("span", null, "There is no network yet.")];
    const whose = agent.for === "worker" ? "the worker" : "this node";
    let text;
    if (agent.phase === "working") text = "Working on task " + agent.task + ": " + agent.title + " (" + minutes(Date.now() - agent.since) + ", " + agent.tool_calls + " tool calls)";
    else if (agent.phase === "waiting") text = "Waiting for a task for " + whose + ".";
    else text = "The agent is stopped." + (agent.last_error ? " " + agent.last_error : "");
    const parts = [h("span", { class: "dot " + (agent.phase === "working" ? "ok" : agent.phase === "waiting" ? "wait" : "") }), h("span", null, text)];
    if (agent.phase !== "stopped" && agent.done) parts.push(h("span", { class: "muted" }, "· " + agent.done + " handed back"));
    return parts;
  }

  let busy = false;
  function renderStatus() {
    el.status.replaceChildren.apply(el.status, statusLine());
    const acts = [];
    if (agent && agent.phase !== "stopped") {
      acts.push(h("button", { class: "danger", disabled: busy, onclick: doStop }, "Stop the agent"));
    } else if (agent) {
      acts.push(h("button", { class: "primary", disabled: busy || !agent.node_up, title: agent.node_up ? "Start with the settings on the Node page" : "Start the " + agent.for + " first", onclick: doStart }, "Start the agent"));
    }
    el.acts.replaceChildren.apply(el.acts, acts);
    el.foot.replaceChildren();
    if (agent && agent.dir) el.foot.append("Full output of each run: ", h("code", null, agent.dir + "/agent-logs"));
    if (agent && agent.command) el.foot.append(h("span", { class: "muted" }, "  ·  " + agent.agent + ": " + agent.command));
  }

  async function doStart() {
    busy = true; renderStatus();
    try { await api("POST", "/agent/start", { tags: agent.tags_setting || "", agent: agent.agent_setting || "", command: agent.command_setting || "" }); }
    catch (e) { toast(e.message); }
    busy = false;
    await poll();
  }

  async function doStop() {
    busy = true; renderStatus();
    try { await api("POST", "/agent/stop"); } catch (e) { toast(e.message); }
    busy = false;
    await poll();
  }

  function kindButtons() {
    return KINDS.map(function (k) {
      const b = h("button", { type: "button", "aria-pressed": String(show.kinds.has(k)), onclick: function () {
        if (show.kinds.has(k)) show.kinds.delete(k); else show.kinds.add(k);
        b.setAttribute("aria-pressed", String(show.kinds.has(k)));
        fillLog();
      } }, k);
      return b;
    });
  }

  function taskSelect() {
    const sel = h("select", { "aria-label": "Task", onchange: function () { show.task = sel.value; fillLog(); } });
    function fill() {
      const cur = show.task;
      const opts = [h("option", { value: "" }, "All tasks")];
      for (const [id, title] of tasks) opts.push(h("option", { value: id }, id + " · " + title));
      sel.replaceChildren.apply(sel, opts);
      sel.value = cur;
    }
    sel.addEventListener("focus", fill);
    fill();
    return sel;
  }

  function build() {
    el.status = h("div", { class: "status" });
    el.acts = h("div", { class: "actions" });
    el.log = h("div", { class: "log mono", role: "log", "aria-live": "off" });
    el.log.addEventListener("scroll", function () {
      const atEnd = el.log.scrollHeight - el.log.scrollTop - el.log.clientHeight < 24;
      if (atEnd !== show.follow) { show.follow = atEnd; el.follow.checked = atEnd; }
    });
    el.count = h("span", { class: "muted" });
    el.foot = h("div", { class: "foot muted" });
    el.follow = h("input", { type: "checkbox", checked: true, onchange: function () { show.follow = el.follow.checked; if (show.follow) el.log.scrollTop = el.log.scrollHeight; } });
    const search = h("input", { type: "search", placeholder: "Search", "aria-label": "Search", oninput: function () { show.text = search.value.trim().toLowerCase(); fillLog(); } });
    const menu = h("nav", { class: "menu" },
      h("a", { href: "/", class: "brand" }, "imece"),
      h("div", { class: "links" }, h("a", { href: "/" }, "Node"), h("a", { href: "/dashboard" }, "Dashboard"), h("a", { href: "/agent", class: "current", "aria-current": "page" }, "Agent log")));
    document.getElementById("app").replaceChildren(
      menu,
      h("div", { class: "bar" }, el.status, h("span", { class: "grow" }), el.acts),
      h("div", { class: "bar" },
        h("span", { class: "kinds" }, kindButtons()),
        taskSelect(), search,
        h("label", null, el.follow, "Follow"),
        h("button", { type: "button", onclick: function () { show.from = seq; fillLog(); }, title: "Hide the entries shown so far" }, "Clear view"),
        h("span", { class: "grow" }), el.count),
      el.log, el.foot);
  }

  let polling = false;
  async function poll() {
    if (polling || !token) return;
    polling = true;
    try {
      const r = await api("GET", "/agent/log?after=" + seq + "&limit=" + MAX);
      lost = false;
      agent = r.agent;
      if (r.entries && r.entries.length) addEntries(r.entries);
      else if (!entries.length) fillLog();
    } catch (e) {
      lost = true;
      if (e.status === 401) { token = ""; fillLog(); }
    }
    polling = false;
    renderStatus();
  }

  loadToken();
  build();
  fillLog();
  poll();
  setInterval(function () { if (document.visibilityState === "visible") poll(); }, 1500);
})();
