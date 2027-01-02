"use strict";
const $ = (s, r = document) => r.querySelector(s);
/* el("div.cls", {attrs}, ...children) */
function el(tag, props, ...kids) {
  const [t, ...cls] = tag.split(".");
  const e = document.createElement(t || "div");
  if (cls.length) e.className = cls.join(" ");
  for (const [k, v] of Object.entries(props || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else if (k in e && k !== "list" && k !== "form") e[k] = v;
    else e.setAttribute(k, v === true ? "" : v);
  }
  e.append(...kids.flat().filter(k => k !== null && k !== undefined && k !== false));
  return e;
}
let S = {}, page = "data", tab = "items", busy = 0;

async function call(name, data, raw) {
  busy++;
  document.body.style.cursor = "progress";
  try {
    const r = await fetch("/api/" + name, { method: "POST", headers: { "X-Forge": "1" }, body: raw || JSON.stringify(data || {}) });
    if (r.status === 403) throw new Error((await r.text()).trim());
    const j = await r.json();
    if (!r.ok) throw new Error(j.error || "Something went wrong");
    return j;
  } catch (e) {
    if (e instanceof TypeError) throw new Error("Hexam Editor is no longer running. Close this window and start it again.");
    throw e;
  } finally { if (!--busy) document.body.style.cursor = ""; }
}
function toast(msg, bad) {
  const t = el("div" + (bad ? ".bad" : ""), {}, msg);
  $("#toasts").append(t);
  setTimeout(() => t.remove(), bad ? 9000 : 3500);
}
const guard = f => async (...a) => { try { return await f(...a); } catch (e) { toast(e.message, true); } };

async function refresh() {
  const r = await fetch("/api/state");
  if (r.status === 403) throw new Error((await r.text()).trim());
  S = await r.json();
  $("#version").textContent = "Version " + S.version + (S.layer ? ", layer " + S.layer : "");
  const ready = !!S.dir;
  $("#bar").style.visibility = ready ? "" : "hidden";
  document.querySelectorAll("#rail [data-page]").forEach(b => { b.disabled = !ready; ready && b.dataset.page === page ? b.setAttribute("aria-current", "page") : b.removeAttribute("aria-current"); });
  if (!ready) return;
  if (S.base === "" && !based && tries < 3) { tries++; baseline(); } else if (!based) baseBar();
  $("#modCount").textContent = S.mods.length || "";
  const sel = $("#editing");
  sel.replaceChildren(...(S.editing ? [] : [el("option", { value: "" }, "No mod chosen")]), ...S.mods.filter(m => !m.error).map(m => el("option", { value: m.id }, m.name)));
  sel.value = S.editing;
  $("#apply").disabled = !S.pending;
  $("#barNote").textContent = S.editingOff ? "This mod is switched off, so its changes stay out of the game. Tick it on the Mods page." : S.testing ? "Test running: every text in the game should start with a star" : S.oldLayer ? `The game still has layer ${S.oldLayer}, this program brings ${S.layer}. Apply to put it in.` : S.replaced ? "The game's files were replaced. Apply again to bring your mods back." : S.pending ? "Changes not in the game yet" : S.applied ? "The game is up to date" : "The game is unmodified";
}

/* ------------------------------------------- the original to compare with */
let based = false, tries = 0; // a check is running; how often one was started
const baseBar = text => {
  const b = $("#base");
  b.hidden = !text && S.base !== "none";
  if (b.hidden) return;
  b.replaceChildren(...(text ? [el("p", {}, text)] : [el("p", {}, el("b", {}, "There is no original to compare mods with. "), (S.edition ? "The SOLData.baf in your game is already modified" : "The SOLData.baf in your game looks like the known one with changes in it") + ", so mods are compared with a modified file and results can be wrong. Choose an unmodified SOLData.baf once. The program keeps what it needs from it."),
    !S.edition && el("button.plain", { onclick: guard(async () => { if (await dialog("Is this game untouched?", el("p", {}, "If nobody has changed the files of this installation, its own data can serve as the original. If they were changed, those changes would count as original from now on."), "It is untouched", () => withBase(() => call("original", { Path: "", On: true })), false)) show(); }) }, "This game is untouched"),
    el("button.plain", { onclick: () => chooseOriginal() }, "Choose an original")].filter(Boolean)));
};
async function withBase(run) {
  based = true;
  baseBar("Reading the game's files and comparing them with the original. This takes a moment and is only done when they have changed.");
  try {
    const r = await run();
    based = false; await refresh();
    if (r.own) await dialog("Another edition of the game", el("p", {}, "The data are not those of the Steam and GOG versions, so the editor has kept the data of your own game as the original to compare mods with. Did somebody change them before? Then choose an untouched SOLData.baf under Game folder."));
    if (r.mod) await dialog("Your game already had changes", el("div.stack", {}, el("p", {}, `Somebody's changes were already in the game's archives. They are now a mod of their own, \u201C${r.mod}\u201D with ${plural(r.changes, "change")}, first in your list. So nothing is lost, and you can edit, merge, switch off or remove them like any other mod.`),
      r.notes.length > 0 && el("details.fold", {}, el("summary", {}, plural(r.notes.length, "note")), el("ul", {}, r.notes.slice(0, 200).map(n => el("li", {}, n))))));
    return r;
  } finally { based = false; baseBar(); }
}
const baseline = guard(async () => { const r = await withBase(() => call("baseline")); if (r.state === "ok") show(); });
/* true once there is an original */
async function chooseOriginal(why) {
  const p = await pickPath(true), sure = el("input", { type: "checkbox" });
  p.at.placeholder = "Path to an unmodified SOLData.baf"; p.at.value = "";
  const r = await dialog("Choose an original SOLData.baf", el("div.stack", {}, why && el("p", {}, why),
    el("p", {}, "This can be a backup you made, or the original beside the Mod Merger tool. Its checksum is compared with the known original. The game is not changed."),
    el("p.note", {}, `No copy at hand? ${S.edition === "Steam" ? "In Steam, right-click Sudeki, Properties, Installed Files, Verify integrity of game files" : S.restoreHint}. The editor then finds the original by itself, and your mods stay in its list.`),
    p.body, el("label", {}, sure, " I am certain this file is unmodified, even if the program does not know it")), "Use as the original", () => withBase(() => call("original", { Path: p.at.value, On: sure.checked })), true);
  if (r) { toast("The original data are kept. Mods are compared with them from now on."); show(); }
  return !!r;
}
const needOriginal = async () => S.base !== "none" || await chooseOriginal("Mods can only be compared properly with the original data.");

/* ---------------------------------------------------------- dialogs */
function dialog(title, body, ok, run, big, no) {
  return new Promise(done => {
    const msg = el("span.msg", { role: "alert" });
    const go = ok && el("button.main", { type: "submit" }, ok), stop = el("button.plain", { type: "button", onclick: () => d.close() }, ok ? no || "Cancel" : "Close");
    let running = false; // closing now and starting again would do the work twice
    const d = el("dialog" + (big ? ".big" : ""), {},
      el("form", { onsubmit: async e => {
        e.preventDefault(); if (running) return; msg.textContent = ""; go.disabled = true;
        const word = go.textContent, slow = setTimeout(() => { msg.textContent = "Working, this can take a moment"; }, 600);
        running = true; stop.disabled = true;
        try { const r = await run(); d.close(); done(r === undefined ? true : r); clearTimeout(slow); } catch (x) { clearTimeout(slow); msg.textContent = x.message; } finally { running = false; go.disabled = stop.disabled = false; go.textContent = word; }
      } }, el("h2", {}, title), body, el("footer", {}, msg, stop, go)));
    d.addEventListener("cancel", e => { if (running) e.preventDefault(); });
    d.addEventListener("close", () => { d.remove(); done(null); });
    document.body.append(d);
    d.showModal();
  });
}
const row = (label, input) => el("label.row", {}, label, input);
async function newMod(why) {
  const n = el("input", { required: true, autofocus: true }), a = el("input", { value: S.author || "" });
  const r = await dialog("New mod", el("div.stack", {}, why && el("p", {}, why), row("Name", n), row("Author", a)), "Create mod", () => {
    S.author = a.value;
    return call("newMod", { Name: n.value, Author: a.value });
  });
  if (r) await refresh();
  return r;
}
async function ensureMod() { return S.editing || newMod("Your changes are saved in a mod. What should it be called?"); }

async function pickPath(baf, fish, from) {
  let cur = "";
  const at = el("input", { placeholder: fish ? "Path to sudeki.fish" : baf ? "Path to the modified .baf file" : "Path to the game folder" });
  const list = el("div.list.dirs");
  const show = guard(async dir => {
    const r = await call("browse", { Dir: dir, Baf: !!baf, Fish: !!fish });
    cur = r.dir; if (!(baf || fish) || !/\.(baf|fish)$/i.test(at.value)) at.value = r.dir;
    const name = p => p.replace(/[\\/]+$/, "").split(/[\\/]/).pop() || p;
    list.replaceChildren(...(r.dir ? [el("button", { type: "button", onclick: () => show(r.up) }, "Up one folder")] : []),
      ...r.dirs.map(p => el("button", { type: "button", onclick: () => show(p) }, name(p) + "\\")),
      ...(r.files || []).map(p => el("button", { type: "button", onclick: () => { at.value = p; at.dispatchEvent(new Event("path")); } }, name(p))));
  });
  show(from || (baf ? S.dir : "")).then(() => { if (!list.childElementCount) show(""); });
  return { at, body: el("div.stack", {}, at, list) };
}

/* ------------------------------------------------------ value editors */
async function setValue(entry, path, value) {
  if (!await ensureMod()) return null;
  const r = await call("set", { Entry: entry, Path: path, Value: value });
  refresh();
  return r;
}
/* An editor for one value; calls changed(newInfo) after it is stored. */
function editor(f, entry, label, changed, pick) {
  let input;
  const store = async v => {
    try { const r = await setValue(entry, f.path, v); if (r) { f.value = r.value; changed(r); } else show(); }
    catch (e) { toast(label + ": " + e.message, true); show(); }
  };
  const show = () => { if (input.type === "checkbox") input.checked = f.value === "true"; else input.value = f.value; };
  if (f.kind === "bool") input = el("input", { type: "checkbox", onchange: () => store(String(input.checked)) });
  else if (pick) {
    input = el("select", { onchange: () => store(input.value) });
    const own = pick.find(i => i[0] === f.value);
    input.append(el("option", { value: f.value }, own ? own[1] : f.value));
    const fill = () => { if (input.childElementCount < 2) { input.append(...pick.filter(i => i[0] !== f.value).map(i => el("option", { value: i[0] }, i[1]))); } };
    input.addEventListener("pointerdown", fill); input.addEventListener("focus", fill);
  } else if (f.kind === "enum" && f.enum) {
    input = el("select", { onchange: () => store(input.value) }, f.enum.map(e => el("option", { value: e }, e)));
    if (!f.enum.includes(f.value)) input.prepend(el("option", { value: f.value }, f.value));
  } else input = el("input", { type: "text", spellcheck: false, inputMode: /^[fiu]\d/.test(f.kind) ? "decimal" : "text", disabled: f.kind === "enum" || f.kind === "hex",
    onchange: () => store(input.value), onkeydown: e => { if (e.key === "Escape") { show(); input.blur(); } } });
  input.setAttribute("aria-label", label);
  show();
  return input;
}
const wasLine = (was, undo) => el("span.was", {}, "was " + (was === "" ? "empty" : was), el("button", { type: "button", onclick: undo }, "Undo"));

/* What other mods that are switched on do, shown in violet. */
let others = true;
const byLine = (mark, shown) => others && mark && el("span.by", { title: mark.mods.join(", ") + ": " + (shown ?? mark.value) }, mark.mods.join(", ") + ": " + ((shown ?? mark.value) === "" ? "empty" : shown ?? mark.value));
const byMods = m => others && m && m.length > 0 && el("span.by", { title: m.join(", ") }, m.length > 2 ? m.length + " other mods" : m.join(", "));
const has = m => others && m && m.length > 0;
const tint = (mine, theirs) => (mine ? ".mine" : theirs ? ".theirs" : "");
/* the switch for it, which is the key to the colours as well */
function othersBox(redo) {
  const c = el("input", { type: "checkbox", checked: others, onchange: () => { others = c.checked; guard(redo)(); } });
  const box = el("label.key", { hidden: true }, c, "Other mods"), own = el("span.key.gold.note", { hidden: true }, "This mod");
  return { parts: [own, box], set: names => { box.style.display = names?.length ? "" : "none"; box.hidden = !names?.length; own.hidden = !S.editing; own.style.display = S.editing ? "" : "none"; box.title = (names || []).join(", "); } };
}

/* --------------------------------------------------------- game data */
const TABS = [["items", "Items"], ["enemies", "Enemies"], ["ai", "Behaviour"], ["attacks", "Attacks"], ["loot", "Drops and chests"], ["characters", "Heroes"], ["levels", "Level-ups"], ["abilities", "Abilities"], ["combat", "Combat rules"], ["level", "Maps"], ["text", "Text"], ["texture", "Textures"], ["model", "Models"], ["anim", "Animations"], ["sound", "Sounds"], ["xml", "XML files"], ["files", "All files"]];
let q = "";
const place = {}; // the open folder of each tab
/* the way to the open folder, and the folders in it */
const crumbs = (r, root, go) => el("nav.crumbs", { "aria-label": "Folder" }, [{ label: root, path: "" }, ...r.crumbs].flatMap((c, i, all) =>
  i === all.length - 1 ? el("b", { "aria-current": "page" }, c.label) : [el("button.link", { onclick: () => go(c.path) }, c.label), " / "]));
const folderRow = (f, go) => el("button.file.folder" + tint(f.changed > 0, others && f.others > 0), { onclick: () => go(f.path) }, el("span", {}, f.label), f.changed > 0 && el("span.dot", {}, f.changed + " changed"), others && f.others > 0 && el("span.by", {}, f.others + " by other mods"), el("span.note", {}, f.count === 1 ? "1 file" : f.count + " files"));
function dataPage() {
  player.pause();
  const body = el("div");
  const tabs = el("div.tabs", { role: "tablist" }, TABS.map(([id, n]) => el("button", { role: "tab", "aria-selected": String(id === tab), onclick: () => { tab = id; q = ""; dataPage(); } }, n)));
  $("#page").replaceChildren(tabs, body);
  const run = { text: textTab, texture: filesTab, sound: soundTab, anim: animTab, model: modelTab, ai: aiTab, files: filesTab, xml: filesTab, level: filesTab, combat: combatTab }[tab] || tableTab;
  run(body).catch(e => { // stays on the page, a passing message would leave it empty
    body.replaceChildren(el("div.report.bad", {}, el("h3", {}, "This page cannot be shown"), el("p", {}, e.message)));
  });
}
function searchBox(onq, hint) {
  let t;
  return el("input", { type: "search", placeholder: hint || "Search", value: q, oninput: e => { q = e.target.value; clearTimeout(t); t = setTimeout(guard(onq), 180); } });
}

const PAGE = 200;
async function tableTab(body) {
  const split = el("div.split"), wrap = el("div.scroll"), here = tab, sets = el("div.sets", { role: "group", "aria-label": "Values to show" }), note = el("span.note"), group = el("select", { "aria-label": "Show", onchange: () => { limit = PAGE; draw(); } });
  let sort = null, dir = 1, only = false, set = "", limit = PAGE, T;
  const load = async () => {
    T = await call("table", { Cat: here, Set: set });
    if (tab !== here) return;
    sets.replaceChildren(...(T.sets || []).map((s, i) => el("button", { "aria-pressed": String(set ? s === set : i === 0), onclick: guard(async () => { set = s; sort = null; await load(); }) }, s)));
    const gs = [...new Set(T.rows.map(r => r.group).filter(Boolean))].sort(), was = group.value;
    group.replaceChildren(el("option", { value: "" }, "All"), ...gs.map(g => el("option", { value: g }, g)));
    group.value = gs.includes(was) ? was : "";
    group.hidden = gs.length < 2;
    key.set(T.others);
    note.textContent = T.note || "Select a name to see every value.";
    draw();
  };
  const draw = () => {
    if (tab !== here) return;
    const cols = T.columns.filter(c => T.rows.some(r => r.cells[c.key]));
    let rows = T.rows.filter(r => (!group.value || r.group === group.value) && (r.name + " " + r.sub).toLowerCase().includes(q.toLowerCase()) && cols.some(c => r.cells[c.key]) && (!only || r.mine > 0 || others && r.others > 0));
    if (sort) rows = [...rows].sort((a, b) => {
      const x = a.cells[sort]?.value, y = b.cells[sort]?.value;
      if (x === undefined || y === undefined) return (x === undefined) - (y === undefined);
      return dir * (isNaN(x) || isNaN(y) ? x.localeCompare(y) : x - y);
    });
    const total = rows.length;
    rows = rows.slice(0, limit);
    wrap.replaceChildren(...[el("table", {},
      el("thead", {}, el("tr", {}, el("th", {}, "Name"), cols.map(c => el("th", { "aria-sort": sort === c.key ? (dir > 0 ? "ascending" : "descending") : "none" },
        el("button", { title: "Sort", onclick: () => { dir = sort === c.key ? -dir : -1; sort = c.key; draw(); } }, c.label))))),
      el("tbody", {}, rows.map(r => {
        const name = el("td"), tell = () => {
          name.className = [r.mine > 0 && "mine", has(r.mods) && "theirs"].filter(Boolean).join(" ");
          name.querySelectorAll(".tell").forEach(x => x.remove());
          name.append(...[r.mine > 0 && el("span.tell", {}, r.mine + " changed"), has(r.mods) && el("span.tell.by", { title: r.mods.join(", ") }, `${r.mods.length > 2 ? r.mods.length + " other mods" : r.mods.join(", ")}: ${r.others} changed`)].filter(Boolean));
        };
        const tr = el("tr", {}, name, cols.map(c => {
          const f = r.cells[c.key], td = el("td");
          if (!f) return td;
          const entry = f.entry || r.entry;
          if (f.locked) { td.textContent = f.value; return td; }
          let was = f.value !== f.was;
          const paint = () => {
            const ch = f.value !== f.was;
            r.mine += ch - was; was = ch; tell();
            td.className = [ch && "changed", others && f.mark && "other"].filter(Boolean).join(" ");
            const say = v => c.pick ? (T.items.find(i => i[0] === v) || [0, v])[1] : v, shown = say(f.was);
            td.replaceChildren(editor(f, entry, r.name + ", " + c.label, paint, c.pick && T.items), ...(ch ? [wasLine(shown, guard(async () => { const x = await setValue(entry, f.path, f.was); f.value = x.value; paint(); }))] : []), ...[f.mark && byLine(f.mark, say(f.mark.value))].filter(Boolean));
          };
          paint();
          return td;
        }));
        name.append(here === "levels" ? el("b", {}, r.name) : el("button.who", { onclick: guard(async () => {
          wrap.querySelectorAll("tr.on").forEach(x => x.classList.remove("on")); tr.classList.add("on");
          await details(split, r.entry, r.base, r.name, load);
        }) }, r.name, r.sub !== r.name && el("small", {}, r.sub)));
        tell();
        return tr;
      }))), total > rows.length && el("p", { style: "padding:10px" }, `${rows.length} of ${total} shown. `, el("button.link", { onclick: () => { limit = total; draw(); } }, "Show all"))].filter(Boolean));
    if (!rows.length) wrap.replaceChildren(el("p.note", { style: "padding:20px" }, only ? others && T.others?.length ? "Nothing here is changed by your mods." : "Nothing here is changed by this mod." : "Nothing matches."));
  };
  const key = othersBox(() => draw());
  const chg = el("input", { type: "checkbox", onchange: () => { only = chg.checked; draw(); } });
  const rule = el("button.plain", { onclick: () => columnDialog(T, here, load) }, "Change a whole column");
  body.replaceChildren(sets, el("div.tools", {}, searchBox(() => { limit = PAGE; draw(); }), group, el("label", {}, chg, " Only changed"), ...key.parts, ...(here !== "loot" && here !== "levels" ? [rule] : []), note), split);
  split.append(wrap);
  await load();
}
async function columnDialog(T, cat, done) {
  const cols = T.columns.filter(c => !c.pick && T.rows.some(r => /^[fiu]\d/.test(r.cells[c.key]?.kind || "")));
  const c = el("select", {}, cols.map(x => el("option", { value: x.key }, x.label)));
  const op = el("select", {}, el("option", { value: "*=" }, "Multiply by"), el("option", { value: "+=" }, "Add"), el("option", { value: "=" }, "Set to"));
  const v = el("input", { value: "1.5", required: true });
  const boss = el("input", { type: "checkbox", checked: true }), foes = T.globs.length === 2;
  if (!await ensureMod()) return;
  await dialog("Change a whole column", el("div.stack", {}, el("p", {}, "Adds one rule to your mod that covers every row. Values you set by hand still win."), row("Column", c), el("div.pair", {}, op, v),
    foes && el("label", {}, boss, " Bosses too")), "Add rule", async () => {
    const col = T.columns.find(x => x.key === c.value);
    await call("rule", { Glob: foes && !boss.checked ? T.globs.slice(0, 1) : T.globs, Path: T.prefix + col.path, Op: op.value, Value: v.value });
    await refresh(); await done();
  });
}

/* every value of one item or file, on the right */
async function details(split, entry, under, title, changed) {
  const tree = await call("view", { Entry: entry, Under: under });
  split.querySelector("aside")?.remove();
  split.classList.add("open"); split.classList.remove("wide");
  const count = v => v.kids ? v.kids.reduce((n, k) => n + count(k), 0) : v.was !== undefined ? 1 : 0;
  const count2 = v => !others ? 0 : v.kids ? v.kids.reduce((n, k) => n + count2(k), 0) : v.mark ? 1 : 0;
  const node = (v, open) => {
    if (v.kind === "group") {
      const n = count(v), o = count2(v), d = el("details", { open: open || n > 0 || o > 0 }, el("summary", {}, v.name, n > 0 && el("i", {}, n + " changed"), o > 0 && el("i.by", {}, o + " by other mods")));
      const fill = () => { if (d.childElementCount < 2) d.append(...v.kids.map(k => node(k, v.kids.length === 1))); };
      if (d.open) fill();
      d.addEventListener("toggle", fill);
      return d;
    }
    const box = el("div.fld");
    const paint = () => {
      const ch = v.was !== undefined && v.was !== v.value;
      box.className = "fld" + (ch ? " changed" : "") + (others && v.mark ? " other" : "");
      const locked = v.locked && !box.dataset.open;
      const e = v.kind === "hex" ? el("code", {}, v.value) : editor(v, entry, v.name, r => { v.value = r.value; v.was = r.was; v.hint = r.hint; paint(); changed && changed(); });
      if (locked) e.disabled = true;
      box.replaceChildren(el("label", {}, v.name), e,
        ...(v.hint ? [el("span.hint", {}, "Text: " + v.hint)] : []),
        ...(locked ? [el("span.hint", {}, "This decides how the game reads the values around it. ", el("button.link", { type: "button", onclick: () => { box.dataset.open = "1"; paint(); } }, "Edit anyway"))] : []),
        ...(v.lo || v.hi ? [el("span.hint", {}, v.lo && v.hi ? `From ${v.lo} to ${v.hi}` : v.lo ? `At least ${v.lo}` : `At most ${v.hi}`)] : []),
        ...(!v.sure && v.kind !== "hex" ? [el("span.hint", {}, "Type is a guess for this value.")] : []),
        ...(ch ? [wasLine(v.was, guard(async () => { const r = await setValue(entry, v.path, v.was); v.value = r.value; paint(); changed && changed(); }))] : []), ...[byLine(v.mark)].filter(Boolean));
    };
    paint();
    return box;
  };
  split.append(el("aside", { "aria-label": title }, el("header", {}, el("div", {}, el("h2", {}, title), el("small", {}, entry)),
    el("button.plain", { onclick: () => { split.querySelector("aside").remove(); split.classList.remove("open"); } }, "Close")), tree.map(v => node(v, tree.length < 4))));
}
async function combatTab(body) {
  const split = el("div.split");
  body.replaceChildren(el("p.note", { style: "margin-bottom:12px" }, "Rules that hold for every fight: spirit strike gain, targeting, turn speed and hit effects."), split);
  await details(split, "CombatGlobals.dat", "", "Combat rules");
  split.classList.remove("open");
  split.style.maxWidth = "720px";
  $("aside header button", split).remove();
}

let textPage = 1, textLang = "Strings.1.dat"; // kept while other tabs are open
async function textTab(body) {
  const out = el("div.texts"), n = el("span.note"), only = el("input", { type: "checkbox", onchange: () => guard(load)() });
  const LANG = ["English", "Japanese", "German", "French", "Spanish", "Italian", "Russian"];
  const lang = el("select", { "aria-label": "Language", onchange: () => guard(load)() }, LANG.map((l, i) => el("option", { value: `Strings.${i + 1}.dat` }, l)));
  let last = "";
  const pager = end => {
    const go = p => guard(async () => { textPage = p; await load(); $("#page").scrollTop = 0; });
    const b = (t, label, f) => el("button.plain", { type: "button", "aria-label": label, onclick: () => go(f())() }, t);
    const no = el("input", { inputMode: "numeric", "aria-label": "Page", onchange: () => go(parseInt(no.value, 10) || 1)() }), of = el("span"), first = b("First", "First page", () => 1), prev = b("Previous", "Previous page", () => textPage - 1), next = b("Next", "Next page", () => textPage + 1), end_ = b("Last", "Last page", () => pages);
    let pages = 1;
    const e = el("nav.pager" + (end ? ".end" : ""), { "aria-label": end ? "Pages, below the texts" : "Pages", hidden: true }, first, prev, "Page", no, of, next, end_);
    return { e, set: r => { pages = r.pages; e.hidden = pages < 2; no.value = r.page; of.textContent = "of " + pages; first.disabled = prev.disabled = r.page < 2; next.disabled = end_.disabled = r.page >= pages; } };
  };
  const top = pager(), foot = pager(true);
  const load = async () => {
    const file = lang.value, now = [file, q, only.checked, others].join("|"); // another search starts on its first page
    if (last && now !== last) textPage = 1;
    last = now; textLang = file;
    const r = await call("texts", { Entry: file, Q: q, On: only.checked, Mine: !others, N: textPage });
    if (tab !== "text") return;
    key.set(r.others); textPage = r.page; top.set(r); foot.set(r);
    const from = (r.page - 1) * r.per;
    n.textContent = r.pages > 1 ? `Texts ${from + 1} to ${from + r.lines.length} of ${r.total}` : plural(r.total, "text");
    out.replaceChildren(...r.lines.map(l => {
      const box = el("div"), orig = l.was ?? l.text;
      const paint = () => {
        const ch = l.text !== orig;
        box.className = [ch && "changed", others && l.mark && "other"].filter(Boolean).join(" ");
        const t = el("textarea", { rows: 1, value: l.text, "aria-label": "Text " + l.key, onchange: guard(async () => { if (await setValue(file, l.key, t.value)) l.text = t.value; paint(); }) });
        box.replaceChildren(el("span", {}, l.key), t, ...(ch ? [wasLine(orig, guard(async () => { await setValue(file, l.key, orig); l.text = orig; paint(); }))] : []), ...[byLine(l.mark)].filter(Boolean));
      };
      paint();
      return box;
    }));
  };
  const key = othersBox(load);
  body.replaceChildren(el("div.tools", {}, searchBox(load, "Search words or a number"), lang, el("label", {}, only, " Only changed"), ...key.parts, n), top.e, out, foot.e);
  lang.value = textLang;
  await load();
}

const size = n => n < 1024 ? n + " bytes" : n < 1048576 ? (n / 1024).toFixed(1) + " KB" : (n / 1048576).toFixed(1) + " MB";
async function filesTab(body) {
  const split = el("div.split"), list = el("div.list.scroll"), n = el("span.note"), way = el("div"), here = tab;
  let inUse = false; // the list of textures seen in the game is open
  const rowOf = (f, extra) => el("button.file" + tint(f.changed, has(f.mods)), { onclick: guard(async () => {
      if (f.kind === "data") { await details(split, f.name, "", f.name); split.querySelector("aside > header").after(saving(f)); }
      else if (f.kind === "texture") texture(split, f.name, () => inUse || load(), f.mods);
      else if (f.kind === "xml") await xmlFile(split, f.name, () => load());
      else if (f.kind === "text") { tab = "text"; q = ""; dataPage(); }
      else {
        split.querySelector("aside")?.remove(); split.classList.add("open"); split.classList.remove("wide");
        split.append(el("aside", { "aria-label": f.name }, el("header", {}, el("div", {}, el("h2", {}, f.name), el("small", {}, size(f.size))),
          el("button.plain", { onclick: () => { split.querySelector("aside").remove(); split.classList.remove("open"); } }, "Close")), saving(f),
          el("p.note", { style: "padding:0 14px 14px" }, "This kind of file can be carried in a mod, but not edited here.")));
      }
    }) }, el("span", {}, f.name), f.changed && el("span.dot", {}, "changed"), byMods(f.mods), el("span.note", {}, { data: "values", texture: "texture", text: "text", xml: "XML", other: "" }[f.kind]), el("span.note", {}, size(f.size)), extra);
  const root = { level: "Maps", texture: "Textures", xml: "XML files", files: "All files" }[here];
  const go = guard(async p => { inUse = false; place[here] = p; q = ""; find.value = ""; await load(); list.scrollTop = 0; });
  const load = async () => {
    const r = await call("files", { Q: q, Cat: here, Path: place[here] || "" });
    if (tab !== here) return;
    way.replaceChildren(crumbs(r, root, go)); key.set(r.others);
    n.textContent = q ? (r.total > r.files.length ? `${r.total} files match, the first ${r.files.length} shown` : `${r.total} files match`) : `${r.below} files`;
    list.replaceChildren(...r.folders.map(f => folderRow(f, go)), ...r.files.map(f => rowOf(f)));
    if (!list.childElementCount) list.replaceChildren(el("p.note", { style: "padding:20px" }, "Nothing matches in this folder."));
  };
  const find = searchBox(load, "Search this folder"), key = othersBox(load);
  const seen = here === "texture" && el("button.plain", { "aria-pressed": "false", onclick: guard(async () => {
    if (inUse) { inUse = false; seen.textContent = "Seen in the game"; return load(); }
    const r = await call("seen");
    inUse = true; seen.textContent = "Back to all textures"; key.set(r.others);
    way.replaceChildren(el("p", { style: "padding:0 0 8px" }, el("b", {}, "Textures the game used when it last ran"), ", the latest first."));
    n.textContent = `${plural(r.files.length, "texture")}, ${r.when}`;
    list.replaceChildren(...r.files.map(f => rowOf(f, el("span.note", {}, `${f.w} by ${f.h}`))));
    list.scrollTop = 0;
  }) }, "Seen in the game");
  body.replaceChildren(el("div.tools", {}, find, ...(seen ? [seen] : []), ...key.parts, n), way, split);
  split.append(list);
  await load();
}
/* a file as the game has it, without the changes of mods */
function saving(f) {
  const src = "/api/original?name=" + encodeURIComponent(f.name);
  return el("div.pair.wrap", { style: "padding:12px 14px" }, el("a.btn", { href: src, download: "" }, "Save original file"),
    /\.ani$/i.test(f.name) && el("a.btn", { href: src + "&set=1", download: "" }, "Save with its animations"));
}
function texture(split, name, changed, mods) {
  split.querySelector("aside")?.remove();
  split.classList.add("open"); split.classList.remove("wide");
  const src = "/api/texture?name=" + encodeURIComponent(name), img = el("img", { alt: name }), info = el("p.note");
  const load = () => { img.src = src + "&v=" + Date.now(); };
  img.onload = () => { info.textContent = `${img.naturalWidth} by ${img.naturalHeight} pixels`; };
  img.onerror = () => { info.textContent = "This texture's format is not supported."; };
  const file = el("input", { type: "file", accept: ".png,.dds,image/png", hidden: true, onchange: guard(async () => {
    if (!file.files[0] || !await ensureMod()) return;
    await call("putTexture?name=" + encodeURIComponent(name), null, file.files[0]);
    file.value = ""; toast("Texture replaced in your mod. Press Apply to game to put it into the game."); load(); refresh(); changed();
  }) });
  load();
  split.append(el("aside", {}, el("header", {}, el("h2", {}, name), el("button.plain", { onclick: () => { split.querySelector("aside").remove(); split.classList.remove("open"); } }, "Close")),
    el("div.pics", {}, has(mods) && el("p.by", {}, "Also changed by " + mods.join(", ") + ":"), has(mods) && el("img", { src: src + "&others=1&v=" + Date.now(), alt: name + " from " + mods.join(", ") }), has(mods) && el("p.note", {}, S.editing ? "In the mod you are editing:" : "The original:"), img, info,
      el("div.pair.wrap", {}, el("button.main", { onclick: () => file.click() }, "Replace texture"), el("a.btn", { href: src + "&save=1", download: "" }, "Save as PNG"), el("a.btn", { href: src + "&dds=1", download: "" }, "Save as DDS"), file),
      el("p.note", {}, "Choose a PNG or DDS file of any size. Larger pictures give more detail in the game. The smaller versions for distant objects are made for you. After Apply, restart the game to see it."),
      S.editing && el("button.link", { onclick: guard(async () => { await call("revertFile", { Entry: name }); load(); refresh(); changed(); }) }, "Use the original texture"))));
}

/* An XML file as text. The mod only keeps the values that differ. */
async function xmlFile(split, name, changed) {
  const V = await call("xml", { Name: name }), key = "xml " + V.name, again = async () => { await refresh(); await changed(); await xmlFile(split, name, changed); };
  split.querySelector("aside")?.remove();
  split.classList.add("open", "wide");
  const E = codeBox({ key, text: V.src, mine: V.mine, label: "Text of " + V.name, tab: "\t", check: src => call("checkXml", { Name: name, Src: src }),
    save: async src => { const r = await call("putXml", { Name: name, Src: src }); delete drafts[key]; toast(r.same ? "This is the original, so the mod holds nothing for it" : "Saved to your mod. Press Apply to game to put it into the game."); await again(); } });
  const find = el("input", { type: "search", placeholder: "Find in this file", "aria-label": "Find in this file", onkeydown: e => {
    if (e.key !== "Enter" || !find.value) return;
    const t = E.src.value.toLowerCase(), w = find.value.toLowerCase(); let at = t.indexOf(w, E.src.selectionEnd); if (at < 0) at = t.indexOf(w);
    if (at < 0) return toast("Not found in this file", true);
    E.src.setSelectionRange(at, at + w.length); E.src.scrollTop = Math.max(0, (E.src.value.slice(0, at).split("\n").length - 8) * 19.5); E.src.focus(); find.focus({ preventScroll: true }); E.state.textContent = "Found in line " + E.src.value.slice(0, at).split("\n").length;
  } });
  const close = () => { split.querySelector("aside").remove(); split.classList.remove("open", "wide"); };
  const file = el("input", { type: "file", accept: ".xml", hidden: true, onchange: guard(async () => {
    if (!file.files[0]) return;
    const b = new Uint8Array(await file.files[0].arrayBuffer()), wide = b[0] === 0xff && b[1] === 0xfe ? "utf-16le" : b[0] === 0xfe && b[1] === 0xff ? "utf-16be" : "";
    let t; try { t = new TextDecoder(wide || "utf-8", { fatal: !wide }).decode(b); } catch { t = new TextDecoder("windows-1252").decode(b); }
    file.value = ""; E.src.value = t.replace(/\0+$/, ""); E.src.dispatchEvent(new Event("input"));
  }) });
  const keep = () => { const a = el("a", { href: URL.createObjectURL(new Blob([E.src.value.replace(/\n/g, "\r\n")], { type: "text/xml" })), download: V.name.split("/").pop() }); a.click(); setTimeout(() => URL.revokeObjectURL(a.href), 1000); };
  split.append(el("aside.xml", {}, el("header", {}, el("h2", {}, V.name), el("button.plain", { onclick: close }, "Close")),
    el("div.stack", {}, el("div.tools", {}, find, E.state, E.save,
      V.mine && el("button.link.danger", { onclick: guard(async () => { await call("dropXml", { Name: name }); delete drafts[key]; toast("Back to the original"); await again(); }) }, "Back to original"),
      !V.mine && drafts[key] !== undefined && el("button.link.danger", { onclick: guard(async () => { delete drafts[key]; await xmlFile(split, name, changed); }) }, "Discard changes")),
      ...[has(V.mods) && el("p.by", {}, "Also changed by " + V.mods.join(", ")), V.odd && el("div.report.warn", {}, el("p", {}, "The original does not follow the rules of XML, so what you type is not checked: " + V.odd)), ...E.parts,
        el("div.pair.wrap", {}, el("button.plain", { onclick: () => file.click() }, "Load an .xml file"), el("button.plain", { onclick: keep }, "Save as .xml"), file),
        el("p.note", {}, V.values ? `The mod holds ${plural(V.values, "value")} of this file, so it goes together with mods that change others.` : V.whole ? "The mod holds the whole file, because more than values changed. Two mods cannot both do that." : "Change values and the mod keeps only those. Add or remove tags and it keeps the whole file."),
        V.launcher && el("p.note", {}, "This file belongs to the launcher, not to the game's archive. The original is kept and comes back when no mod changes it."),
        V.mine && el("details", {}, el("summary", {}, "The original"), el("pre.report", {}, V.original))].filter(Boolean))));
}

/* ------------------------------------------------------------- sounds */
const player = new Audio();
let playing = null; // the button of the sound that plays
const stopped = () => { if (playing) { playing.textContent = playing.dataset.name; playing.setAttribute("aria-pressed", "false"); playing = null; } };
["ended", "pause", "error"].forEach(e => player.addEventListener(e, stopped));
function playButton(name, src, label) {
  const b = el("button.plain.play", { type: "button", "aria-pressed": "false", "aria-label": name + " " + label, onclick: async () => {
    const was = playing === b;
    player.pause(); stopped();
    if (was) return;
    playing = b; b.textContent = "Stop"; b.setAttribute("aria-pressed", "true");
    player.src = src + "&v=" + Date.now();
    try { await player.play(); } catch (e) { if (e.name !== "AbortError") { stopped(); toast("This sound could not be played", true); } }
  } }, name);
  b.dataset.name = name;
  return b;
}
const time = s => s < 60 ? s.toFixed(1) + " s" : Math.floor(s / 60) + ":" + String(Math.floor(s % 60)).padStart(2, "0") + " min";
/* WAV files go as they are; the browser unpacks MP3, OGG, FLAC and others. */
async function asWav(file) {
  if (/\.wav$/i.test(file.name)) return file;
  let a;
  try { a = await new OfflineAudioContext(2, 1, 44100).decodeAudioData(await file.arrayBuffer()); } catch { throw new Error("This file could not be read as sound. Try a WAV or MP3 file."); }
  const ch = Math.min(2, a.numberOfChannels), n = a.length, v = new DataView(new ArrayBuffer(44 + n * ch * 2));
  const text = (o, t) => [...t].forEach((c, i) => v.setUint8(o + i, c.charCodeAt(0)));
  text(0, "RIFF"); v.setUint32(4, 36 + n * ch * 2, true); text(8, "WAVEfmt "); v.setUint32(16, 16, true); v.setUint16(20, 1, true); v.setUint16(22, ch, true);
  v.setUint32(24, a.sampleRate, true); v.setUint32(28, a.sampleRate * ch * 2, true); v.setUint16(32, ch * 2, true); v.setUint16(34, 16, true); text(36, "data"); v.setUint32(40, n * ch * 2, true);
  for (let k = 0; k < ch; k++) { const d = a.getChannelData(k); for (let i = 0; i < n; i++) v.setInt16(44 + (i * ch + k) * 2, Math.max(-1, Math.min(1, d[i])) * 32767, true); }
  return new Blob([v]);
}

async function soundTab(body) {
  const split = el("div.split"), list = el("div.list.scroll"), n = el("span.note"), way = el("div");
  let open = "";
  const go = guard(async p => { place.sound = p; q = ""; find.value = ""; await load(); list.scrollTop = 0; });
  const load = async () => {
    const r = await call("sounds", { Q: q, Path: place.sound || "" });
    if (tab !== "sound") return;
    way.replaceChildren(crumbs(r, "Sounds", go)); key.set(r.others);
    n.textContent = `${r.total} sounds`;
    list.replaceChildren(...r.folders.map(f => folderRow(f, go)), ...r.banks.map(b => { const x = el("button.file" + tint(b.changed > 0, has(b.mods)), { "aria-current": b.key === open ? "true" : null, onclick: guard(async () => { open = b.key; mark(); await soundBank(split, b.key, load); }) },
      el("span", {}, b.name), b.changed > 0 && el("span.dot", {}, b.changed + " changed"), byMods(b.mods), el("span.note", {}, b.hits ? `${b.hits} of ${b.count} match` : b.count === 1 ? "1 sound" : b.count + " sounds"), el("span.note", {}, time(b.seconds))); x.dataset.key = b.key; return x; }));
    if (!list.childElementCount) list.replaceChildren(el("p.note", { style: "padding:20px" }, q ? "Nothing matches in this folder." : "No sound files were found in " + r.dir + "."));
  };
  const mark = () => list.querySelectorAll("[data-key]").forEach(b => b.dataset.key === open ? b.setAttribute("aria-current", "true") : b.removeAttribute("aria-current"));
  const find = searchBox(async () => { await load(); if (open) await soundBank(split, open, load); }, "Search sounds, such as footstep"), key = othersBox(async () => { await load(); if (open) await soundBank(split, open, load); });
  body.replaceChildren(el("div.tools", {}, find, ...key.parts, n), way, split);
  split.append(list);
  await load();
}
async function soundBank(split, key, changed) {
  const r = await call("soundList", { Entry: key });
  player.pause();
  const old = split.querySelector("aside"), top = old && old.dataset.key === key ? old.scrollTop : 0;
  old?.remove();
  split.classList.add("open"); split.classList.remove("wide");
  const title = key.split("/").pop().replace(/\.xwb$/i, ""), find = q.trim().toLowerCase();
  const hits = r.sounds.filter(s => find && s.name.toLowerCase().includes(find)), rows = hits.length ? hits : r.sounds;
  const again = async () => { await refresh(); await changed(); await soundBank(split, key, changed); };
  const src = s => `/api/sound?bank=${encodeURIComponent(key)}&n=${s.n}`;
  const file = el("input", { type: "file", accept: "audio/*,.wav,.mp3,.ogg,.flac,.m4a", hidden: true });
  let target = null;
  file.onchange = guard(async () => {
    const f = file.files[0];
    if (!f || !await ensureMod()) return;
    const w = await asWav(f);
    file.value = "";
    await call(`putSound?bank=${encodeURIComponent(key)}&n=${target.n}`, null, w);
    toast("Sound replaced in your mod. Press Apply to game to put it into the game.");
    await again();
  });
  const line = s => {
    const name = s.name || "Sound " + s.n;
    return el("div.snd" + (s.changed ? ".changed" : "") + (has(s.mods) ? ".other" : ""), {}, s.plays ? playButton("Play", src(s), name) : el("span"),
      el("div", {}, el("b", {}, name), el("small", {}, `${s.n}, ${time(s.seconds)}, ${s.format}`), has(s.mods) && el("span.by", {}, "Replaced by " + s.mods.join(", ")),
        s.changed && el("span.was", {}, playButton("Play original", src(s) + "&orig=1", name), el("button", { type: "button", onclick: guard(async () => { await call("revertSound", { Entry: key, N: s.n }); await again(); }) }, "Undo"))),
      s.plays && el("a.link", { href: src(s) + "&save=1", download: "", "aria-label": "Save " + name + " as WAV" }, "Save"),
      s.plays && el("button.link", { "aria-label": "Replace " + name, onclick: () => { target = s; file.click(); } }, "Replace"));
  };
  const box = el("aside", { "aria-label": title }, el("header", {}, el("div", {}, el("h2", {}, title), el("small", {}, hits.length ? `${hits.length} of ${r.sounds.length} sounds match` : `${r.sounds.length} sounds`)),
    el("button.plain", { onclick: () => { player.pause(); split.querySelector("aside").remove(); split.classList.remove("open"); } }, "Close")),
    el("p.note.pad", {}, "Replace a sound with a WAV, MP3, OGG or FLAC file. It is converted to the format of the original and can be longer or shorter."), file, ...rows.map(line));
  box.dataset.key = key;
  split.append(box);
  box.scrollTop = top;
}

/* -------------------------------------------------------------- mods */
/* A mod that can do more than set values was added, but is off until this is answered. */
async function allow(r) {
  const what = (r.risks || []).map(x => el("li", {}, x[0].toUpperCase() + x.slice(1) + "."));
  const ok = await dialog(`Do you trust \u201C${r.name}\u201D?`, el("div.stack", {},
    r.poses && el("p", {}, el("b", {}, "It says it is by Hexam Editor, but it is not one of the mods that come with this program.")),
    what.length > 0 && el("p", {}, "It brings more than changed values:"), what.length > 0 && el("ul", {}, what),
    el("p", {}, "It is in your list, but switched off. Use it only if you know where it comes from. \u201CView as text\u201D on the Mods page shows what is in it. Make a copy of your saved games before you try mods with scripts.")), "Use this mod", () => call("enable", { ID: r.id, On: true }), false, "Leave it off");
  toast(ok ? `${r.name} is on` : `${r.name} stays off. Tick it on the Mods page to use it`);
}
function modsPage() {
  const list = el("div.list"), rep = el("div.stack.gap");
  const imp = el("input", { type: "file", accept: ".sudekimod,.sudekipack,.zip,.txt", multiple: true, hidden: true, onchange: () => { take([...imp.files]); imp.value = ""; } });
  const take = guard(async files => {
    for (const f of files) {
      if (f.name.toLowerCase().endsWith(".baf")) { toast("Use \"Convert a .baf mod\" for whole archives.", true); continue; }
      const r = await call("importMod", null, f);
      toast(r.already ? `This mod is already in your list as \u201C${r.name}\u201D` : `${r.name} ${r.replaced ? "replaces the earlier version" : "added"} with ${r.changes} ${r.changes === 1 ? "change" : "changes"}`);
      if (!r.already && (r.risks || r.poses)) await allow(r);
    }
    Object.assign(find, { q: "", use: "", kind: "", hits: null }); // what was added is to be seen
    await refresh(); modsPage();
  });
  const again = async () => { await refresh(); modsPage(); };
  const check = guard(async () => {
    const f = await call("diagnose"), text = f.map(x => ({ ok: "OK    ", note: "      ", bad: "CHECK " })[x.level] + x.text).join("\n");
    const bad = f.filter(x => x.level === "bad");
    await dialog("Changes not showing in the game?", el("div.stack", {},
      el("div.report" + (bad.length ? ".bad" : ""), {}, el("h3", {}, bad.length ? "Found something" : "Everything is in place"), bad.length ? el("ul", {}, bad.map(x => el("li", {}, x.text))) : el("p", {}, "The changed files are in the archives the game reads. Run the star test below to see whether the game picks them up.")),
      el("div.stack", {}, el("h3", {}, "Star test"), el("p", {}, "Puts a * before every text in the game. Start the game and look at any item name or message. If you see stars, the game reads this tool's changes, and a value that still looks the same comes from the saved game."),
        el("div", {}, el("button.plain", { type: "button", onclick: guard(async e => { const on = !S.testing; e.target.disabled = true; await call("test", { On: on }); await refresh(); e.target.disabled = false; e.target.textContent = S.testing ? "End star test" : "Start star test"; toast(on ? "Stars are in the game. Start it now." : "Stars removed"); }) }, S.testing ? "End star test" : "Start star test"))),
      el("div.stack", {}, el("h3", {}, "Report"), el("textarea.src", { readOnly: true, style: "height:180px", value: text, "aria-label": "Report" }),
        el("div", {}, el("button.plain", { type: "button", onclick: async () => { await navigator.clipboard.writeText(text); toast("Report copied"); } }, "Copy report"))),
      el("label", {}, el("input", { type: "checkbox", checked: S.overlay, onchange: guard(async e => { await call("method", { On: e.target.checked }); await refresh(); toast("Press Apply to game to use this"); }) }), " Put changes into Fonts.baf instead of SOLData.baf")), null, null, true);
    again();
  });
  /* past the next one that is shown, which is the next one of all without a search */
  const rows = () => [...list.querySelectorAll(".mod:not([hidden])")].map(e => e.dataset.id);
  const move = guard(async (id, by) => {
    const l = rows(), to = l[l.indexOf(id) + by], o = S.mods.map(m => m.id).filter(x => x !== id);
    if (!to) return;
    o.splice(o.indexOf(to) + (by > 0 ? 1 : 0), 0, id);
    await call("order", { Order: o }); again();
  });
  S.mods.forEach(m => {
    const on = el("input", { type: "checkbox", checked: m.enabled, "aria-label": "Use " + m.name, onchange: guard(async () => { await call("enable", { ID: m.id, On: on.checked }); again(); }) });
    list.append(el("div.mod" + (m.enabled ? "" : ".off"), { "data-id": m.id },
      el("div.ord", {}, el("button", { title: "Move up", "aria-label": "Move up", onclick: () => move(m.id, -1) }, "\u25B2"), el("button", { title: "Move down", "aria-label": "Move down", onclick: () => move(m.id, 1) }, "\u25BC")),
      on,
      el("div", {}, el("h3", {}, m.name), m.error ? el("p.err", {}, m.error) : el("p", {}, `${m.needs ? (m.changes ? plural(m.changes, "change") + " and a" : "A") + " change to the game program" : plural(m.changes, "change")}, ${size(m.bytes)}${m.author ? ", by " + m.author : ""}${m.version ? ", version " + m.version : ""}`), m.description && el("p", {}, m.description), m.risks && el("p.note", {}, "Contains " + m.risks.map(x => x.split(",")[0]).join(" and ") + "."), el("p.found", { hidden: true }), el("p.clash", { hidden: true }), m.same && el("p.err", {}, `Does exactly the same as \u201C${m.same}\u201D above. You can remove one of them.`)),
      el("div.acts", {}, !m.error && el("button.link", { onclick: guard(async () => { await call("editMod", { ID: m.id }); page = "data"; await refresh(); show(); }) }, "Edit values"),
        !m.error && el("button.link", { onclick: () => modInfo(m, again) }, "Details"),
        !m.error && el("button.link", { onclick: guard(() => source(m, again)) }, "View as text"),
        el("a", { href: "/api/export?id=" + m.id, download: "" }, "Share file"),
        el("button.link.danger", { onclick: async () => { if (await dialog("Remove " + m.name + "?", el("p", {}, "It leaves the game the next time you apply. The file is deleted when you close the editor."), "Remove mod", () => call("deleteMod", { ID: m.id }))) again(); } }, "Remove"))));
  });
  if (!S.mods.length) list.append(el("p", { style: "padding:22px" }, "No mods yet. Create one, start from quick balance, or drop a .sudekimod file here."));
  const finder = modFinder(list);
  const clash = checker(rep), full = r => { clash(r); rep.scrollIntoView({ behavior: "smooth", block: "start" }); };
  const bar = el("div.report.warn.bar", { id: "clashBar", hidden: true, role: "status" }, el("b"), el("button.main", { type: "button", onclick: async () => { await clash.fix(); rep.scrollIntoView({ behavior: "smooth", block: "start" }); } }, "Quick fix"), el("button.link", { type: "button", onclick: guard(async () => full(await call("check"))) }, "Show them"));
  $("#page").replaceChildren(
    el("div.tools", {}, el("h1", { style: "margin-right:auto" }, "Mods"),
      el("button.plain", { onclick: () => balance(again) }, "Quick balance"), el("button.plain", { onclick: () => imp.click() }, "Add mod file"), imp,
      el("button.plain", { onclick: () => convert(again) }, "Convert a .baf mod"),
      el("button.plain", { onclick: () => mergeDialog(again) }, "Merge mods")),
    el("p.note", { style: "margin-bottom:12px" }, "When two mods set the same value, the lower one wins, unless you choose otherwise under Check for conflicts."),
    bar, finder, list,
    el("div.tools.gap", {}, el("button.plain", { onclick: guard(async () => { clash(await call("check")); }) }, "Check for conflicts"), el("button.plain", { onclick: check }, "Changes not showing?"),
      S.applied && el("button.plain", { onclick: guard(async () => { await call("restore"); toast("The original game data is back"); again(); }) }, "Remove all mods from the game"),
      el("button.link", { onclick: guard(() => call("showMods")) }, "Open the mods folder")), rep);
  if (S.mods.filter(m => m.enabled && !m.error).length > 1) call("check").then(r => { if (bar.isConnected) badges(r); }).catch(() => {}); // looks by itself
  const pg = $("#page");
  pg.ondragover = e => { e.preventDefault(); if (page === "mods") pg.classList.add("drop"); };
  pg.ondragleave = () => pg.classList.remove("drop");
  pg.ondrop = e => { e.preventDefault(); pg.classList.remove("drop"); if (page === "mods") take([...e.dataTransfer.files]); };
}
/* The search over the list. It stays as it is while the page is drawn anew. */
const find = { q: "", use: "", kind: "", hits: null, n: 0 };
const KINDS = { values: "Values", texts: "Texts", textures: "Textures", models: "Models", animations: "Animations", sounds: "Sounds", shaders: "Shaders", scripts: "Scripts", files: "Whole files", program: "Changes to the game program" };
function modFinder(list) {
  const has = Object.keys(KINDS).filter(k => S.mods.some(m => (m.holds || []).includes(k)));
  if (!has.includes(find.kind)) find.kind = "";
  if (S.mods.length < 2) Object.assign(find, { q: "", use: "", kind: "", hits: null });
  const said = el("span.note", { role: "status" }), none = el("p", { hidden: true, style: "padding:22px" });
  const clear = el("button.link", { type: "button", onclick: () => { Object.assign(find, { q: "", use: "", kind: "", hits: null }); q.value = use.value = kind.value = ""; find.n++; draw(); q.focus(); } }, "Show all");
  const draw = () => {
    let n = 0;
    list.querySelectorAll(".mod[data-id]").forEach(e => {
      const m = S.mods.find(x => x.id === e.dataset.id), hit = find.hits && find.hits[m.id], p = e.querySelector(".found");
      e.hidden = !!(find.hits && !hit || find.use && (find.use === "on") !== m.enabled || find.kind && !(m.holds || []).includes(find.kind));
      p.hidden = !hit || !hit.n;
      if (!p.hidden) p.textContent = "Changes " + hit.first.map(x => x.title + (x.what ? ": " + x.what : "")).join("; ") + (hit.n > hit.first.length ? `; and ${hit.n - hit.first.length} more` : "");
      n += !e.hidden;
    });
    const l = list.querySelectorAll(".mod:not([hidden])");
    l.forEach((e, i) => { const [up, down] = e.querySelectorAll(".ord button"); up.disabled = i === 0; down.disabled = i === l.length - 1; });
    const any = !!(find.hits || find.use || find.kind);
    said.textContent = any ? `${n} of ${plural(S.mods.length, "mod")}` : "";
    clear.hidden = !any; none.hidden = n > 0 || !any;
    none.textContent = find.q ? `No mod fits \u201C${find.q}\u201D. The search looks at names, authors, descriptions and everything the mods change.` : "No mod fits this choice.";
  };
  const look = guard(async () => {
    const mine = ++find.n, r = find.q ? await call("findMods", { Q: find.q }) : null;
    if (mine === find.n) { find.hits = r; draw(); } // not when something else was typed since
  });
  let wait;
  const q = el("input", { type: "search", value: find.q, placeholder: "Search mods and what they change", "aria-label": "Search mods", oninput: () => { find.q = q.value.trim(); clearTimeout(wait); wait = setTimeout(() => q.isConnected && look(), 150); } });
  const use = el("select", { "aria-label": "Switched on or off", onchange: () => { find.use = use.value; draw(); } }, el("option", { value: "" }, "On and off"), el("option", { value: "on" }, "Switched on"), el("option", { value: "off" }, "Switched off"));
  const kind = el("select", { "aria-label": "What they change", onchange: () => { find.kind = kind.value; draw(); } }, el("option", { value: "" }, "All kinds"), has.map(k => el("option", { value: k }, KINDS[k])));
  use.value = find.use; kind.value = find.kind;
  list.append(none); draw();
  if (find.q) look(); // the mods may have changed
  return el("div.tools.finder", { role: "search", hidden: S.mods.length < 2 }, q, use, kind, said, clear);
}
const plural = (n, one, many) => n + " " + (n === 1 ? one : many || one + "s");
/* The result of putting mods together. pick(key, id) sets who wins one clash,
   or every clash with the key "*"; without an id the order decides again. */
function report(box, r, pick, fix) {
  const C = r.counts, items = a => el("ul", {}, a.slice(0, 200).map(x => el("li", {}, `${x.mod}: ${x.where}: ${x.message}`)), a.length > 200 && el("li", {}, `and ${a.length - 200} more`));
  const winner = c => c.touches.filter(t => !t.lost).map(t => t.mod).join(" and ");
  const says = t => t.does ? `${t.does}, which gives ${t.value}` : t.value;
  const head = c => el("div.spot-h", {}, el("b", {}, c.title), el("span", {}, c.what), c.file !== c.title && el("small", { title: c.path }, c.file));
  const rowClash = c => el("section.spot", {}, head(c), c.was && el("p.note", {}, "Original: " + c.was),
    !c.settled && el("p.open", {}, "Not decided yet, so the order of the list counts."),
    el("div", { role: "radiogroup", "aria-label": "Who wins: " + c.title + ", " + c.what }, c.touches.map(t => el("label" + (t.lost ? ".lost" : ""), {},
      pick && el("input", { type: "radio", name: "w" + c.key, checked: !t.lost && c.touches.filter(x => !x.lost).at(0) === t, onchange: () => pick(c.key, t.id) }),
      el("b", {}, t.mod), el("span", {}, says(t)), el("small", {}, t.lost ? "overridden" : c.settled ? "wins, chosen" : "wins")))),
    pick && c.settled && r.favourite === "" && el("button.link", { type: "button", onclick: () => pick(c.key, "") }, "Let the order decide"));
  const rowSum = c => el("section.spot", {}, head(c), el("p", {}, [c.was ? "Original " + c.was : "", ...c.touches.map(t => `${t.mod}: ${says(t)}`)].filter(Boolean).join(", then ")));
  const fold = (title, why, list, f, n) => n > 0 && el("details.fold", {}, el("summary", {}, title), el("p.note", {}, why), list.map(f), n > list.length && el("p.note", {}, `The first ${list.length} of ${n} are shown.`));
  const clashList = el("div"), draw = q => clashList.replaceChildren(...r.conflicts.filter(c => !q || [c.title, c.what, c.file, ...c.touches.map(t => t.mod)].join(" ").toLowerCase().includes(q)).map(rowClash));
  draw("");
  const text = () => [`${plural(C.conflicts, "conflict")}, ${C.combined} combined, ${C.agreed} the same`, "",
    ...r.mods.map(m => `${m.name}: ${plural(m.total, "change")}, ${m.lost} overridden`), "",
    ...r.errors.map(x => `ERROR ${x.mod}: ${x.where}: ${x.message}`), ...r.warnings.map(x => `NOTE ${x.mod}: ${x.where}: ${x.message}`),
    ...r.conflicts.map(c => `CONFLICT ${c.file}, ${c.path}${c.was ? ` (original ${c.was})` : ""}: ` + c.touches.map(t => `${t.mod}: ${says(t)}${t.lost ? " (overridden)" : " (wins)"}`).join("; ")),
    ...r.combined.map(c => `COMBINED ${c.file}, ${c.path} (original ${c.was}): ` + c.touches.map(t => `${t.mod}: ${says(t)}`).join("; ")),
    ...r.agreed.map(c => `SAME ${c.file}, ${c.path}: ${c.touches.map(t => t.mod).join(", ")}`)].join("\n");
  const parts = [
    r.errors.length > 0 && el("div.report.bad", {}, el("h3", {}, "Must be fixed before applying"), items(r.errors)),
    r.fixed && el("div.report", { role: "status" }, el("h3", {}, r.fixed.length ? "Quick fix done" : "Nothing left to fix"),
      r.fixed.length > 0 && el("ul", {}, r.fixed.map(f => el("li", {}, `${f.mod} wins in ${plural(f.n, "place")}: ${f.why}`))),
      r.fixed.length > 0 && el("p", {}, "You can change each one below. ", el("button.link", { type: "button", onclick: () => fix(r.before) }, "Undo the quick fix"))),
    el("div.report" + (C.open ? ".warn" : ""), {}, el("h3", {}, C.open ? plural(C.open, "conflict") + " to decide" : C.conflicts ? `${plural(C.conflicts, "conflict")}, all decided` : "No conflicts"),
      el("p", {}, C.conflicts ? C.open ? "Mods set the same thing to different values, so only one of them can count. Quick fix decides for you: smaller mods win over bigger ones, and a mod that only repeats the original value gives way. You can also choose below." : "Where mods set the same thing to different values, it is clear who wins." : `${plural(r.values, "value")} in ${plural(r.files, "game file")}${r.sounds ? `, and ${plural(r.sounds, "sound")}` : ""}.`)),
    r.mods.length > 1 && el("table.sums", {}, el("thead", {}, el("tr", {}, ["Mod", "Changes", "Shared places where it counts", "Overridden"].map(x => el("th", {}, x)))),
      el("tbody", {}, r.mods.map(m => el("tr", {}, el("td", {}, m.name), el("td", {}, m.total), el("td", {}, m.works), el("td" + (m.lost ? ".lostn" : ""), {}, m.lost))))),
    C.conflicts > 0 && el("div.tools", {}, fix && C.open > 0 && el("button.main", { type: "button", onclick: () => fix() }, "Quick fix"), pick && el("label", {}, "When mods clash ", el("select", { onchange: e => pick("*", e.target.value) }, el("option", { value: "" }, "the lower one in the list wins"), r.mods.map(m => el("option", { value: m.id, selected: r.favourite === m.id }, m.name + " wins")))),
      C.conflicts > 8 && el("input", { type: "search", placeholder: "Search conflicts", oninput: e => draw(e.target.value.trim().toLowerCase()) }),
      pick && (r.own > 0 || r.favourite) && el("button.link", { type: "button", onclick: () => pick("", "") }, "Forget all my choices")),
    clashList, C.conflicts > r.conflicts.length && el("p.note", {}, `The first ${r.conflicts.length} of ${C.conflicts} conflicts are shown.`),
    fold(`${plural(C.combined, "place")} where changes combine`, "These mods build on each other, for example one sets a value and another doubles it. Both count.", r.combined, rowSum, C.combined),
    fold(`${plural(C.agreed, "place")} with the same change`, "Several mods do the same here, so nothing is lost.", r.agreed, c => el("section.spot", {}, head(c), el("p", {}, `${c.final}, from ${winner(c)}`)), C.agreed),
    fold(`${plural(C.shared, "file")} changed by several mods without touching the same value`, "These work side by side.", r.shared, x => el("section.spot", {}, el("div.spot-h", {}, el("b", {}, x.where), el("span", {}, x.mods.join(", ")))), C.shared),
    r.warnings.length > 0 && el("details.fold", { open: !C.conflicts }, el("summary", {}, plural(r.warnings.length, "note")), items(r.warnings)),
    el("div", {}, el("button.link", { type: "button", onclick: guard(async () => { await navigator.clipboard.writeText(text()); toast("Report copied"); }) }, "Copy the full report"))];
  box.replaceChildren(...parts.filter(Boolean));
}
/* what the list of mods says about conflicts */
function badges(r) {
  document.querySelectorAll(".mod[data-id]").forEach(e => {
    const m = r.mods.find(x => x.id === e.dataset.id), p = e.querySelector(".clash");
    p.hidden = !m || !m.open;
    if (!p.hidden) p.textContent = `Conflicts with ${m.with.join(", ")} in ${plural(m.open, "place")}`;
  });
  const bar = $("#clashBar");
  if (bar) bar.hidden = !r.counts.open || !!r.errors.length;
  if (bar && !bar.hidden) bar.querySelector("b").textContent = `${plural(r.counts.open, "conflict")} between your mods.`;
}
/* the report for the mods that are switched on; choices are saved at once */
const checker = box => {
  const after = async r => { report(box, r, pick, fix); await refresh(); badges(r); };
  const pick = guard(async (key, id) => after(await call("choose", { Path: key, ID: id })));
  const fix = guard(async back => {
    const r = await (back ? call("choices", { Values: back }) : call("quickFix"));
    await after(r);
    toast(back ? "Quick fix undone" : r.fixed.length ? "Conflicts solved. Press Apply to game to use this" : "There was nothing left to fix");
  });
  return Object.assign(r => { report(box, r, pick, fix); badges(r); }, { fix });
};

async function mergeDialog(done) {
  if (!await needOriginal()) return;
  const picked = new Set(S.mods.filter(m => m.enabled && !m.error).map(m => m.id)), choices = { ...S.choices };
  const list = el("div.list.picks"), res = el("div.stack"), name = el("input", { required: true, placeholder: "Name for the merged mod" }), off = el("input", { type: "checkbox", checked: true });
  let turn = 0;
  const ids = () => S.mods.filter(m => picked.has(m.id)).map(m => m.id);
  const look = guard(async () => {
    const mine = ++turn;
    if (ids().length < 2) { res.replaceChildren(el("p.note", {}, "Choose at least two mods.")); return; }
    const r = await call("mergeCheck", { Order: ids(), Values: choices });
    if (mine === turn) result(r);
  });
  const put = c => { Object.keys(choices).forEach(k => delete choices[k]); Object.assign(choices, c); };
  const result = r => report(res, r, (key, id) => { if (!key) put({}); else if (id) choices[key] = id; else delete choices[key]; look(); }, async back => {
    if (back) { put(back); look(); return; }
    guard(async () => { const mine = ++turn, x = await call("quickFix", { Order: ids(), Values: choices }); if (mine === turn) { put(x.choices); result(x); } })();
  });
  const draw = () => {
    list.replaceChildren(...S.mods.filter(m => !m.error).map(m => el("label.file", {}, el("input", { type: "checkbox", checked: picked.has(m.id), onchange: e => { e.target.checked ? picked.add(m.id) : picked.delete(m.id); look(); } }), el("span", {}, m.name), el("span.note", {}, plural(m.changes, "change")))));
  };
  draw(); look();
  const r = await dialog("Merge mods", el("div.stack", {}, el("p", {}, "Makes one new mod that does exactly what these mods do together. The mods themselves stay as they are."),
    list, el("div", {}, el("button.link", { type: "button", onclick: () => convert(async () => { const had = new Set(S.mods.map(m => m.id)); await refresh(); S.mods.forEach(m => { if (!had.has(m.id)) picked.add(m.id); }); draw(); look(); }) }, "Add a mod from a .baf file")),
    res, row("Name", name), el("label", {}, off, " Switch the merged mods off, so that only the new one is used")), "Merge", () => call("merge", { Order: ids(), Values: choices, Name: name.value, On: off.checked }), true);
  if (r) { toast(`${r.name}: ${plural(r.changes, "change")}`); done(); }
}
async function modInfo(m, done) {
  const f = {}, r = (k, l, v) => row(l, f[k] = el("input", { value: v || "" }));
  if (await dialog("Mod details", el("div.stack", {}, r("Name", "Name", m.name), r("Author", "Author", m.author), r("Version", "Version", m.version), r("Description", "Description", m.description), r("Link", "Web page", m.link)), "Save details",
    () => call("modInfo", { ID: m.id, ...Object.fromEntries(Object.entries(f).map(([k, i]) => [k, i.value])) }))) done();
}
async function source(m, done) {
  const r = await call("source", { ID: m.id }), t = el("textarea.src", { value: r.src, spellcheck: false, "aria-label": "Mod text" });
  if (await dialog(m.name, el("div.stack", {}, el("p.note", {}, "This is the whole mod. The text after \u201Cwas\u201D is a note about the original value."), t), "Save text", () => call("saveSource", { ID: m.id, Src: t.value }), true)) done();
}
async function convert(done) {
  if (!await needOriginal()) return;
  const p = await pickPath(true), n = el("input", { required: true, placeholder: "Name for the new mod" });
  p.at.addEventListener("path", () => { if (!n.dataset.own) {
    const w = p.at.value.split(/[\\/]/), f = w.pop().replace(/\.baf$/i, "");
    n.value = (/^(soldata|fonts)$/i.test(f) && w.length > 1 ? w.pop() : f).replace(/_/g, " "); // the folder says more than "SOLData"
  } });
  n.addEventListener("input", () => { n.dataset.own = "1"; });
  const r = await dialog("Convert a .baf mod", el("div.stack", {}, el("p", {}, "Choose a modified SOLData.baf or Fonts.baf that someone shared. It is compared with the original game data, and only the differences are kept."), p.body, row("Name", n)), "Convert", () => call("importBaf", { Path: p.at.value, Name: n.value }));
  if (r) { toast(r.already ? `This mod is already in your list as \u201C${r.name}\u201D` : `${r.name}: ${r.changes} ${r.changes === 1 ? "change" : "changes"} found`); (r.notes || []).slice(0, 4).forEach(x => toast(x)); if (!r.already && r.risks) await allow(r); done(); }
}
async function balance(done) {
  const T = [["EnemyHP", "Enemy health"], ["EnemyDamage", "Enemy damage"], ["XP", "Experience from enemies"], ["WeaponDamage", "Your weapon damage"], ["Prices", "Shop prices"], ["PlayerHealth", "Starting health"]];
  const n = el("input", { value: "My balance", required: true }), boss = el("input", { type: "checkbox", checked: true }), v = {};
  const box = el("div.stack", {}, el("p", {}, "Makes a small mod that scales the whole game. You can fine-tune single values afterwards."), row("Name", n), T.map(([k, l]) => {
    const o = el("output", {}, "x1"), r = v[k] = el("input", { type: "range", min: 0.25, max: 4, step: 0.05, value: 1, style: "flex:1", "aria-label": l, oninput: () => { o.textContent = "x" + r.value; } });
    return el("div.pair", {}, el("span", { style: "width:190px" }, l), r, el("span", { style: "width:46px;text-align:right" }, o));
  }), el("label", {}, boss, " Bosses too"));
  if (await dialog("Quick balance", box, "Create mod", () => call("tweak", { Tweak: { Name: n.value, Bosses: boss.checked, ...Object.fromEntries(T.map(([k]) => [k, +v[k].value])) } }))) done();
}

/* -------------------------------------------------------- saved games */
let SV = null; // the open save, and what was changed in it: {data, money, bag: {id: count}, heroes: {file: {key: value}}}
const fresh = d => ({ data: d, money: null, bag: {}, heroes: {}, repair: false });
const edits = () => SV ? (SV.money !== null) + SV.repair + Object.keys(SV.bag).length + Object.values(SV.heroes).reduce((n, h) => n + Object.keys(h).length, 0) : 0;
const letGo = async () => !edits() || await dialog("Leave this save?", el("p", {}, "Your changes to it have not been saved."), "Discard changes", async () => true);

async function savesPage() {
  const L = await call("saves"), pg = $("#page");
  const openIt = guard(async p => { if (!await letGo()) return; SV = fresh(await call("openSave", { Path: p })); savesPage(); });
  const other = guard(async () => {
    const p = await pickPath(false, true, L.slots.length ? L.dir : "");
    if (!await dialog("Open another save", p.body, "Open", async () => { const d = await call("openSave", { Path: p.at.value }); if (!await letGo()) return; SV = fresh(d); }, true)) return;
    savesPage();
  });
  const slots = el("div.list.slots", {}, L.slots.map(s => el("button.file", { "aria-current": SV && SV.data.path === s.path ? "true" : null, onclick: () => openIt(s.path) },
    el("span", {}, el("b", {}, s.name), s.place && el("small", {}, s.place)), el("span.note", {}, s.played && el("small", {}, "Played " + s.played), el("small", {}, s.when)))));
  const left = el("div.stack", {}, L.slots.length ? slots : el("p.note", {}, "No saves were found in " + L.dir + ". Save once in the game, or open a sudeki.fish file."), el("div", {}, el("button.plain", { onclick: other }, "Open another save")));
  const right = el("div.stack");
  pg.replaceChildren(el("div.tools", {}, el("h1", {}, "Saved games")), el("div.saves", {}, left, right));
  if (SV) saveBody(right); else right.append(el("p.note", {}, "Choose a save to change money, the bag, and the heroes. A backup is made before anything is written."));
}

function saveBody(box) {
  const D = SV.data;
  const count = el("span.note", { role: "status" }), go = el("button.main", { onclick: guard(async () => {
    const e = { money: SV.money === null ? "" : SV.money, bag: Object.fromEntries(Object.entries(SV.bag).map(([k, v]) => [k, +v])), heroes: SV.heroes, repair: SV.repair };
    if (Object.values(e.bag).some(v => !Number.isInteger(v))) throw new Error("Counts in the bag must be whole numbers");
    SV = fresh(await call("writeSave", { Path: D.path, Sum: D.sum, Save: e }));
    toast("Saved. Load this save in the game to see the changes."); savesPage();
  }) }, "Save changes"), drop = el("button.plain", { onclick: () => { SV = fresh(D); savesPage(); } }, "Undo all");
  const tally = () => { const n = edits(); count.textContent = n ? (n === 1 ? "1 change" : n + " changes") + " not saved yet" : "No changes"; go.disabled = drop.disabled = !n; };

  /* one value: get and put work on the edits, was is what the save holds */
  const field = (label, was, get, put, opt) => {
    const box = el("div.fld"), i = opt && opt.options ? el("select", {}, opt.options.map(o => el("option", { value: o[0] }, o[1]))) : el("input", { inputMode: "numeric", spellcheck: false });
    if (opt && opt.options && !opt.options.some(o => o[0] === was)) i.prepend(el("option", { value: was }, was === "-1" ? "Nothing" : "Item " + was));
    i.setAttribute("aria-label", (opt && opt.who ? opt.who + ": " : "") + label);
    const draw = () => {
      const v = get(), on = v !== undefined && v !== null && v !== was;
      i.value = on ? v : was; box.classList.toggle("changed", on);
      const name = opt && opt.options ? (opt.options.find(o => o[0] === was) || [0, was])[1] : was;
      box.replaceChildren(el("label", {}, label), i, ...(on ? [wasLine(opt && opt.none ? "not in the bag" : name, () => { put(null); draw(); tally(); })] : opt && opt.help ? [el("span.hint", {}, opt.help)] : []));
    };
    i.addEventListener("change", () => { const v = i.value.trim(); put(v === was || v === "" ? null : v); draw(); tally(); });
    draw();
    return box;
  };
  const inHero = h => (k => [() => (SV.heroes[h.file] || {})[k], v => {
    const o = SV.heroes[h.file] = SV.heroes[h.file] || {};
    if (v === null) delete o[k]; else o[k] = v;
    if (!Object.keys(o).length) delete SV.heroes[h.file];
  }]);
  const heroes = D.heroes.map(h => {
    const at = inHero(h), many = (t, vs, o) => vs?.length ? [el("h3", {}, t), ...vs.map(v => field(v.name, v.value, ...at(v.key), { who: h.name, help: v.help, options: v.options || undefined, ...o }))] : [];
    return el("section.hero", {}, el("h2", {}, h.name), h.error ? el("p.note", {}, "This record cannot be shown: " + h.error + ". It is left as it is.") : "", ...many("Stats", h.stats), ...many("In use", (h.gear || []).filter(g => g.options)), ...many("Abilities, steps bought", h.skills));
  });

  /* bag */
  const list = el("div.bag"), names = Object.fromEntries(D.items.map(i => [i.id, i]));
  const drawBag = () => {
    const have = new Set(D.bag.map(b => b.id)), rows = [...D.bag, ...Object.keys(SV.bag).filter(id => !have.has(+id)).map(id => ({ ...names[id], count: 0 }))];
    const groups = {};
    rows.forEach(b => (groups[b.group] = groups[b.group] || []).push(b));
    list.replaceChildren(...Object.entries(groups).map(([g, bs]) => el("section", {}, el("h3", {}, g), bs.map(b => {
      const f = field(b.name, String(b.count), () => SV.bag[b.id], v => { if (v === null) delete SV.bag[b.id]; else SV.bag[b.id] = v; if (!b.count && v === null) setTimeout(drawBag); }, { who: "Bag", none: !b.count });
      f.title = "0 to " + b.limit;
      return f;
    }))));
  };
  drawBag();
  const pick = el("select", { "aria-label": "Item to add" });
  const fillPick = () => {
    const groups = {};
    D.items.filter(i => !D.bag.some(b => b.id === i.id) && SV.bag[i.id] === undefined).forEach(i => (groups[i.group] = groups[i.group] || []).push(i));
    pick.replaceChildren(el("option", { value: "" }, "Choose an item"), ...Object.entries(groups).map(([g, is]) => el("optgroup", { label: g }, is.map(i => el("option", { value: i.id }, i.name)))));
  };
  fillPick();
  pick.addEventListener("change", () => { if (!pick.value) return; SV.bag[pick.value] = "1"; drawBag(); fillPick(); tally(); });

  const backups = D.backups.length > 0 && el("section", {}, el("h2", {}, "Backups"), el("p.note", {}, "Each is the save as it was before a change made here."),
    el("div.list.backs", {}, D.backups.map(b => el("div.file", {}, el("span", {}, b.when), el("span.note", {}, [b.place, b.played].filter(Boolean).join(", ")),
      el("button.link", { onclick: guard(async () => {
        if (!await dialog("Bring this backup back?", el("p", {}, "The save goes back to " + b.when + ". The save as it is now is kept as a backup too."), "Bring back", async () => { SV = fresh(await call("restoreSave", { Path: D.path, Sum: D.sum, ID: b.id })); })) return;
        toast("The backup is back in place"); savesPage();
      }) }, "Bring back")))));
  tally();
  box.append(el("div.tools.savebar", {}, el("div", {}, el("h2", {}, D.name), el("span.note", {}, [D.place, D.played && "played " + D.played].filter(Boolean).join(", "))), count, drop, go),
    ...(D.running ? [el("p.note", {}, "The game is running. Changes count the next time you load this save. If you save over it in the game, they are lost.")] : []),
    ...(D.partyCount > D.partyMax ? [el("div.report.bad", {}, el("p", {}, `The game cannot load this save. It counts ${D.partyCount} characters, but a save has room for only ${D.partyMax}, so the game would wait for one that is not there.`),
      SV.repair ? el("p", {}, "The repair is made when you save the changes.") : el("button.plain", { onclick: () => { SV.repair = true; savesPage(); } }, "Repair"))] : []),
    ...(D.hurt ? [el("div.report.warn", {}, el("p", {}, `This save is damaged: ${D.hurt}. What could be read is shown, but the game will probably not load it.`))] : []),
    el("div.money", {}, field("Money", D.money, () => SV.money, v => { SV.money = v; }, { help: "0 to " + D.moneyMax })),
    el("div.heroes", {}, heroes),
    el("section", {}, el("div.tools", {}, el("h2", {}, "Bag"), pick, el("span.note", {}, "Set a count to 0 to take an item out. Quest items can affect the story.")), list),
    ...(backups ? [backups] : []));
}

/* -------------------------------------------------------------- play */
let watchGame = 0;
async function playPage() {
  const OWN = 65; // the angle of view the game has in most places
  const E = await call("engine"), V = {}, grid = el("div.set");
  const HELP = { "FullScreen/Value": "Turn this off for a window or a borderless window.", TriLinear: "A switch the original launcher never offered.", ShadowFilter: "Softens shadow edges.", relax_audio_cap: "Turn on if voices sound rushed or slow.", dpi: "Turn on if the picture is blurry or cut off on a scaled display." };
  const add = (key, s, help) => {
    let i, cell;
    if (s.kind === "bool") { i = el("input", { type: "checkbox", checked: s.value === "true" }); V[key] = () => String(i.checked); }
    else if (s.range) { i = el("input", { type: "range", min: s.range[0], max: s.range[1], step: s.range[2], value: s.value || OWN }); V[key] = () => +i.value === OWN ? "" : String(+i.value); cell = angle(i, help); }
    else if (s.options) { i = el("select", {}, s.options.map(o => el("option", { value: o[0] }, o[1]))); i.value = s.value || s.options[0][0]; V[key] = () => i.value; }
    else if (s.kind === "slider") { i = el("input", { type: "range", min: s.min, max: s.max, step: 0.05, value: s.value || 1 }); V[key] = () => i.value; cell = gamma(i); }
    else { i = el("input", { value: s.value, inputMode: "numeric" }); V[key] = () => i.value; }
    i.setAttribute("aria-label", s.name);
    grid.append(el("span", {}, s.name), ...(cell || [i, el("p", {}, help || "")]));
    return i;
  };
  /* The game raises every shade to the power of this value, so more is darker. */
  const gamma = i => {
    const out = el("output"), info = el("p"), shades = () => el("div.shades", { "aria-hidden": "true" }, Array.from({ length: 12 }, () => el("i"))), was = shades(), now = shades();
    const paint = () => {
      const g = +i.value, full = inp["FullScreen/Value"];
      const word = Math.abs(g - 1) < 0.01 ? "original" : g < 1 ? "brighter" : "darker";
      out.textContent = g.toFixed(2) + ", " + word;
      i.setAttribute("aria-valuetext", out.textContent);
      i.style.setProperty("--at", (g - i.min) / (i.max - i.min) * 100 + "%");
      [[was, 1], [now, g]].forEach(([s, p]) => [...s.children].forEach((x, k) => { const v = Math.round(255 * (k / 11) ** p); x.style.background = `rgb(${v},${v},${v})`; }));
      info.replaceChildren("The upper strip is the original, the lower one is your setting. ",
        ...(full && !full.checked ? [el("b", {}, "Full screen is off, so the game ignores this. ")] : ["Works in full screen only. "]),
        ...(word === "original" ? [] : [el("button.link", { type: "button", onclick: () => { i.value = 1; paint(); i.dispatchEvent(new Event("change", { bubbles: true })); } }, "Back to the original")]));
    };
    i.addEventListener("input", paint); repaint = paint;
    return [el("div.gamma", {}, i, out, was, now), info];
  };
  /* How wide the view is, in degrees. */
  const angle = (i, help) => {
    const out = el("output"), info = el("p");
    const paint = () => {
      const n = +i.value !== OWN;
      out.textContent = i.value + "\u00b0" + (n ? "" : ", original");
      i.setAttribute("aria-valuetext", out.textContent);
      info.replaceChildren(help + " ", ...(n && !i.disabled ? [el("button.link", { type: "button", onclick: () => { i.value = OWN; paint(); i.dispatchEvent(new Event("change", { bubbles: true })); } }, "Back to the original")] : []));
    };
    i.addEventListener("input", paint); paint();
    return [el("div.gamma", {}, i, out), info];
  };
  let repaint = () => {};
  const head = t => grid.append(el("h2", { style: "grid-column:1/-1;margin-top:14px" }, t));
  const [w, h, ...rest] = E.settings;
  head("Picture and sound");
  const first = grid.children.length;
  const wi = el("input", { value: w.value, inputMode: "numeric", "aria-label": "Width" }), hi = el("input", { value: h.value, inputMode: "numeric", "aria-label": "Height" });
  V[w.id] = () => wi.value; V[h.id] = () => hi.value;
  const [dw, dh] = thisScreen(), mine = shapeOf(dw, dh);
  const shape = el("select", { "aria-label": "Aspect ratio" }), size = el("select", { "aria-label": "Resolution" }), own = el("div.pair", {}, wi, "by", hi), shapeInfo = el("p"), sizeInfo = el("p");
  shape.append(...SHAPES.map(([n]) => el("option", { value: n }, n + (n === mine ? " (this screen)" : ""))), el("option", { value: "" }, "Other"));
  if (mine) shape.prepend([...shape.options].find(o => o.value === mine)); // the one that fits comes first
  const store = () => wi.dispatchEvent(new Event("change", { bubbles: true }));
  const same = (a, b) => a === dw && b === dh, small = (a, b) => a <= dw && b <= dh, AUTO = "auto";
  /* The sizes of a shape, the largest first. Those above the screen's need the
     borderless window, which fits the picture to the screen, so only the
     screen's own shape has them. They end at 4K. */
  const fits = n => {
    const l = (SHAPES.find(x => x[0] === n) || [0, []])[1].filter(([a, b]) => small(a, b) || n === mine && b <= 2400 && !E.cannot.borderless);
    const put = (a, b) => l.some(x => x[0] === a && x[1] === b) || l.push([a, b]);
    if (n === mine) { put(dw, dh); if (dh * 2 <= 2400 && !E.cannot.borderless) put(dw * 2, dh * 2); }
    if (n && shapeOf(+wi.value, +hi.value) === n) put(+wi.value, +hi.value);
    return l.sort((a, b) => b[0] * b[1] - a[0] * a[1]);
  };
  const k4 = (a, b) => b === 2160 || b === 2400 ? ", 4K" : "";
  let auto = E.chosen.borderless === "on"; // the borderless window with the size of the screen
  const sizes = () => {
    const full = !!inp.borderless?.value;
    if (full) shape.value = mine;
    const l = fits(shape.value), other = !shape.value && !full;
    size.replaceChildren(...(full ? [el("option", { value: AUTO }, `This screen, ${dw} by ${dh}`)] : []), ...l.filter(([a, b]) => !full || !same(a, b)).map(([a, b]) =>
      el("option", { value: a + "x" + b }, `${a} by ${b}${k4(a, b)}${same(a, b) ? " (this screen)" : small(a, b) ? "" : full ? " (sharper)" : " (borderless)"}`)));
    size.value = full && (auto || same(+wi.value, +hi.value)) ? AUTO : wi.value + "x" + hi.value;
    size.hidden = other; own.hidden = !other; own.style.display = other ? "" : "none";
    shape.disabled = full;
    const big = !small(+wi.value, +hi.value);
    shapeInfo.textContent = full ? "The borderless window has the shape of your screen." : shape.value && mine && shape.value !== mine ? `Your screen is ${mine}. In full screen, this shape leaves bars or is stretched, depending on your graphics driver.` : "";
    sizeInfo.textContent = other ? "Any size from 640 by 480." : full && size.value !== AUTO ? (big ? "The game draws a larger picture, which is fitted to your screen. That gives finer edges and detail, but is harder work for the graphics card. Lower anti-aliasing if it runs slowly." : "The game draws a smaller picture, which is enlarged to fill your screen. That runs faster, but is softer.") : full ? "Follows the real size of your screen at every start. Choose 4K for a sharper picture." : l.some(([a, b]) => !small(a, b)) ? "Sizes above your screen's turn on the borderless window, which fits them to the screen." : "";
  };
  const pickShape = () => { const l = fits(shape.value).filter(([a, b]) => small(a, b) && (shapeOf(a, b) === shape.value || same(a, b))); if (shape.value && l.length) { [wi.value, hi.value] = l[0]; } sizes(); store(); };
  shape.addEventListener("change", e => { e.stopPropagation(); pickShape(); });
  size.addEventListener("change", e => {
    e.stopPropagation(); auto = size.value === AUTO;
    [wi.value, hi.value] = auto ? [dw, dh] : size.value.split("x");
    if (!small(+wi.value, +hi.value) && !inp.borderless.value) { inp.borderless.value = "on"; inp["FullScreen/Value"].checked = false; repaint(); }
    sizes(); store();
  });
  grid.append(el("span", {}, "Aspect ratio"), shape, shapeInfo, el("span", {}, "Resolution"), el("div", {}, size, own), sizeInfo);
  const inp = {};
  rest.slice(0, 6).forEach(s => { inp[s.id] = add(s.id, s, HELP[s.id]); });
  repaint();
  inp["FullScreen/Value"].addEventListener("change", () => repaint());
  const last = grid.children.length;
  const li = add("logos", { name: "Skip intro videos", kind: "bool", value: String(E.logos) }, E.cannot.intro ? "Skips the logos. The other intro videos cannot be skipped with this version of the game program." : E.half ? "Only the logos are skipped so far. Tick this to skip the other intro videos as well." : "Skips the logos, the opening movie and the movie at the start of a new game.");
  let touched = !E.half; li.addEventListener("input", () => { touched = true; }); V.logos = () => touched ? String(li.checked) : "keep";
  head("Controls");
  rest.slice(6).forEach(s => { inp[s.id] = add(s.id, s); });
  if (E.ownOptions) { // an edition with its own way to keep these
    const all = [...grid.children], from = all.indexOf(li) + 2;
    [...all.slice(first, last), ...all.slice(from)].forEach(x => { x.hidden = true; x.style.display = "none"; });
    all[first - 1].after(el("p", { style: "grid-column:1/-1" }, "This edition of the game keeps its display settings and controls in its own way. Change them in the game or its own setup program."));
  }
  const views = ["mouse", "fov", "eyesfov"], patches = E.patches.filter(p => !p.hidden);
  const patch = p => { const less = p.id === "borderless"; // its second form is chosen through the resolution
    const i = add("patch/" + p.id, { name: p.name, options: less ? p.options.slice(0, 2) : p.options, range: p.range, value: less && E.chosen[p.id] ? "on" : E.chosen[p.id] }, E.cannot[p.id] || ((E.byMods || []).includes(p.id) ? "On because a mod in the game needs it. " : "") + p.help); i.disabled = !!E.problem || !!E.cannot[p.id] || (E.byMods || []).includes(p.id);
    if (i.disabled) delete V["patch/" + p.id]; // else what a mod switched on would stay when the mod is gone
    if (p.id === "mouse") i.addEventListener("change", () => { const look = inp["EnableMouse/Value"]; if (i.value && look) look.checked = true; }); // it needs the mouse
    if (p.id === "borderless") {
      V["patch/borderless"] = () => i.value && !auto ? "scale" : i.value;
      inp.borderless = i; const full = inp["FullScreen/Value"];
      i.addEventListener("change", () => { if (i.value) { auto = true; full.checked = false; } if (i.value || !small(+wi.value, +hi.value)) { wi.value = dw; hi.value = dh; } repaint(); sizes(); });
      full.addEventListener("change", () => { if (full.checked && i.value) { i.value = ""; if (!small(+wi.value, +hi.value)) { wi.value = dw; hi.value = dh; } sizes(); } }); // it is one or the other
    }
  };
  head("Quality of life");
  if (!E.problem) patches.filter(p => views.includes(p.id)).sort((a, b) => views.indexOf(a.id) - views.indexOf(b.id)).forEach(patch);
  const H = E.hud, hudPick = (name, value, options, help) => {
    const i = el("select", { "aria-label": name }, options.map(o => el("option", { value: o[0] }, o[1])));
    i.value = value;
    i.addEventListener("change", guard(async e => {
      e.stopPropagation(); // not a setting of the game, so not through save()
      const was = E.hud, now = { size: +hudSize.value, key: +hudKey.value };
      try { await call("setHud", { Hud: now }); E.hud = now; } catch (x) { hudSize.value = was.size || 100; hudKey.value = was.key || 0; throw x; }
    }));
    grid.append(el("span", {}, name), i, el("p", {}, help));
    return i;
  };
  const hudSize = hudPick("HUD size", H.size || 100, E.hudSizes.map(n => [n, n === 100 ? "Original" : n + "%"]), "Can be changed while in game using borderless window.");
  const hudKey = hudPick("HUD toggle", H.key || 0, E.hudKeys, "Press this key to toggle the HUD.");
  const wind = el("select", { "aria-label": "SFX fix", disabled: E.noWind }, [["", "Original"], ["low", "Quieter"], ["lower", "Much quieter"], ["off", "Silent"]].map(o => el("option", { value: o[0] }, o[1])));
  wind.value = E.wind;
  wind.addEventListener("change", guard(async e => {
    e.stopPropagation();
    try { await call("setWind", { Value: wind.value }); E.wind = wind.value; } catch (x) { wind.value = E.wind; throw x; }
  }));
  grid.append(el("span", {}, "SFX fix"), wind, el("p", {}, E.noWind ? "The sound file Envir_KMO.XSB is not in the game folder." : "Aklorian Stronghold wind effect volume fix."));
  head("Launcher options");
  E.switches.forEach(s => add("switch/" + s.id, s, HELP[s.id]));
  head("Sudeki.exe update");
  if (E.problem) grid.append(el("p", { style: "grid-column:1/-1;color:var(--bad)" }, "Not available: " + E.problem));
  patches.filter(p => !views.includes(p.id)).forEach(patch);
  shape.value = shapeOf(+w.value, +h.value); sizes();
  /* The rest is not a setting of the game, so it does not go through save(). */
  const quiet = i => { i.addEventListener("change", e => e.stopPropagation()); return i; };
  head("Start in a level");
  const lev = quiet(el("select", { "aria-label": "Level" }, E.levels.map(l => el("option", { value: l.id }, l.name)))), levInfo = el("p");
  const who = E.heroes.map(n => quiet(el("input", { type: "checkbox", value: n, checked: true }))), whoRow = [el("span", {}, "Heroes"), el("div.checks", {}, who.map(i => el("label", {}, i, " " + i.value))), el("p")];
  lev.value = E.levels.some(l => l.id === sessionStorage.level) ? sessionStorage.level : E.levels[0].id;
  const levels = () => {
    const l = E.levels.find(x => x.id === lev.value), dev = l.id === E.levels[0].id;
    sessionStorage.level = l.id;
    levInfo.textContent = dev && !E.devRoom ? "This version of the game does not have the developer room in its data." : l.help + (dev ? "" : " The makers' own test start sets up the heroes, the story and the quest.");
    whoRow.forEach(x => { x.style.display = dev ? "" : "none"; }); go.disabled = dev && !E.devRoom;
  };
  const go = el("button.plain", { onclick: guard(() => startGame(lev.value, who.filter(i => i.checked).map(i => i.value))) }, "Start here");
  lev.addEventListener("change", levels);
  grid.append(el("span", {}, "Level"), lev, levInfo, ...whoRow, el("span"), go, el("p", {}, "Skips the title screen. This does not touch your saved games as long as you do not save in the game."));
  levels();
  head("Crash log and debugging");
  const mode = quiet(el("select", { "aria-label": "Crash log" }, [["", "Off"], ["log", "Crash log"], ["keys", "Crash log and debug keys"]].map(o => el("option", { value: o[0] }, o[1])))), modeInfo = el("p"), crashList = el("div.crashes");
  const modes = () => { modeInfo.replaceChildren(...(mode.value === "keys" ? ["In a level: ", el("b", {}, "F5"), " free camera, ", el("b", {}, "F6"), " debug menu with the place where you stand, ", el("b", {}, "F7"), " slow, fast and normal, ", el("b", {}, "F8"), " pause, ", el("b", {}, "F11"), " wireframe. The free camera is steered with a second controller."] : [mode.value ? "When the game crashes, a report says where, in which level and with which mods. It uses the runtime layer." : "Only crashes of a game started from this program are noted, without details."])); };
  mode.addEventListener("change", guard(async () => {
    try { await call("setDebug", { Value: mode.value }); toast("Counts from the next start of the game"); } catch (e) { mode.value = (await call("debug")).mode; throw e; } finally { modes(); }
  }));
  const showCrash = guard(async c => { const { text } = await call("crash", { ID: c.id }); dialog("Crash of " + c.when.replace(/(\d\d)-(\d\d)-(\d\d)$/, "$1:$2:$3"), el("div.stack", {}, el("pre.report", { tabIndex: 0 }, text), el("div", {}, el("button.plain", { type: "button", onclick: async () => { await navigator.clipboard.writeText(text); toast("Report copied"); } }, "Copy report"))), null, null, true); });
  let shown = null;
  const debug = async () => {
    const d = await call("debug"), now = JSON.stringify([d.crashes, d.places]);
    if (shown === null) { mode.value = d.mode; modes(); }
    if (now === shown) return;
    if (shown !== null && d.crashes.length && !shown.includes(d.crashes[0].id)) toast("The game crashed. The report is on this page");
    shown = now;
    crashList.replaceChildren(...(d.crashes.length ? [
      el("div.list", { "aria-label": "Crashes" }, d.crashes.map(c => el("button.file", { type: "button", onclick: () => showCrash(c) }, el("span", {}, c.what), el("span.note", {}, [c.level, c.when.replace(/(\d\d)-(\d\d)-(\d\d)$/, "$1:$2")].filter(Boolean).join(", "))))),
      el("div.tools", {}, el("button.link", { type: "button", onclick: guard(() => call("showCrashes")) }, "Open the folder"), el("button.link.danger", { type: "button", onclick: guard(async () => { if (await dialog("Delete all crash reports?", el("p", {}, "They cannot be brought back."), "Delete", () => call("dropCrashes"))) await debug(); }) }, "Delete all"))] : [el("p.note", {}, "No crashes so far.")]),
      ...(d.places.length ? [el("p.note", {}, "Places noted with F6: " + d.places.join("; "))] : []));
  };
  grid.append(el("span", {}, "Crash log"), mode, modeInfo, el("span", {}, "Reports"), crashList);
  guard(debug)();
  clearInterval(watchGame);
  watchGame = setInterval(() => { if (page !== "play") clearInterval(watchGame); else debug().catch(() => clearInterval(watchGame)); }, 3000);
  const state = el("span.note", { role: "status" });
  const save = async () => {
    state.textContent = "Saving";
    try { await call("saveEngine", { Values: Object.fromEntries(Object.entries(V).map(([k, f]) => [k, f()])) }); state.textContent = "Saved to the game"; }
    catch (e) { state.textContent = "Not saved"; throw e; }
  };
  beforeStart = save;
  grid.addEventListener("change", guard(save));
  $("#page").replaceChildren(el("div.tools", {}, el("h1", { style: "margin-right:auto" }, "Launcher"),
    state),
    el("p.note", {}, S.steam ? "Steam should be running. " : "", "Every choice here is saved to the game at once, so it also counts when you start the game the usual way, except the ones under \u201CLauncher options\u201D. Close the game before you change anything. Key bindings are still set in the original launcher."),
    ...(S.sudekifix ? [el("p.note", {}, "SudekiFix is installed. Its features only switch on with the GOG version of the program.")] : []), grid);
}

/* ----------------------------------------------------------- shaders */
let shader = "", watch = 0;
async function shadersPage() {
  const D = await call("shaders"), left = el("div.stack"), right = el("div.stack"), state = el("div.stack");
  if (!D.mine.some(s => s.title === shader)) shader = D.mine[0]?.title || "";
  const again = async t => { if (t !== undefined) shader = t; await refresh(); await shadersPage(); };
  const cur = D.mine.find(s => s.title === shader);
  const status = R => state.replaceChildren(...[
    R.foreign && el("div.report.bad", {}, el("p", {}, "Another program's d3d9.dll is in the game folder, such as ReShade or a graphics wrapper. This editor leaves it alone, so shaders cannot run. Remove that file to use them.")),
    !R.on && el("div.report.warn", {}, el("p", {}, "The runtime layer is switched off, so shaders do not run.")),
    R.on && !R.foreign && !R.installed && D.mine.length + D.others.length > 0 && el("p.note", {}, "Press Apply to game once to put your shaders into the game. After that, changes show within a second or two while the game runs."),
    R.installed && R.on && R.old && el("div.report.warn", {}, el("p", {}, "The game still has the runtime layer of an earlier version. Close the game and press Apply to game once.")),
    R.installed && (R.errors || []).length > 0 && el("div.report.bad", {}, el("h3", {}, "The game could not use a shader"), el("ul", {}, R.errors.map(e => el("li", {}, e)))),
    R.installed && R.ran && !(R.errors || []).length && el("p.note", {}, `In the game at ${R.ran}: ${(R.ready || []).join(", ") || "no shaders"}${R.textures ? `, and ${plural(R.textures, "texture")} replaced` : ""}.${R.waits ? " Shaders that need depth start with the first 3D scene." : ""}`)].filter(Boolean));
  status(D.runtime);

  const add = el("select", { "aria-label": "Add a shader", onchange: guard(async () => {
    const p = D.presets[add.value]; add.value = "";
    if (!p || !await ensureMod()) return;
    const have = D.mine.map(s => s.title.toLowerCase()); let t = p.title;
    for (let i = 2; have.includes(t.toLowerCase()); i++) t = p.title + " " + i;
    await call("putShader", { Name: t, Src: p.src }); await again(t);
  }) }, el("option", { value: "" }, "Add a shader"), D.presets.map((p, i) => el("option", { value: i }, p.title)));
  left.append(add,
    D.mine.length > 0 ? el("div.list", { "aria-label": "Shaders in this mod" }, D.mine.map(s => el("button.file", { "aria-current": s.title === shader ? "true" : null, onclick: () => again(s.title) }, el("span", {}, s.title)))) : el("p.note", {}, S.editing ? "This mod has no shaders yet." : "Add one, and a mod is made for it."),
    ...(D.others.length ? [el("h3", {}, "From other mods"), el("div.list", {}, D.others.map(s => el("div.file.theirs", {}, el("span", {}, s.title), byMods(s.mods))))] : []));

  if (cur) {
    const name = el("input", { value: cur.title, maxLength: 60, "aria-label": "Name" }), src = el("textarea.src", { value: cur.src, spellcheck: false, "aria-label": "Shader code" }), saved = el("span.note", { role: "status" }), knobs = el("div.knobs");
    let t = 0, last = cur.title;
    const store = guard(async () => {
      clearTimeout(t);
      try { await call("putShader", { ID: last, Name: name.value, Src: src.value }); } catch (e) { saved.textContent = "Not saved"; throw e; }
      const moved = last !== name.value; last = shader = name.value; saved.textContent = "Saved"; refresh();
      if (moved) again(shader);
    });
    const soon = () => { saved.textContent = "Saving"; clearTimeout(t); t = setTimeout(store, 400); };
    cur.knobs.forEach(k => {
      const out = el("output", {}, k.value), step = (k.max - k.min) >= 20 ? 1 : 0.01;
      const line = new RegExp(`(static\\s+const\\s+float\\s+${k.name}\\s*=\\s*)-?[\\d.]+`);
      const i = el("input", { type: "range", min: k.min, max: k.max, step, value: k.value, "aria-label": k.label, oninput: () => { const v = (+i.value).toFixed(step < 1 ? 2 : 0); out.textContent = v; src.value = src.value.replace(line, (_, a) => a + (step < 1 ? v : v + ".0")); soon(); } });
      i.value = k.value;
      knobs.append(el("label", {}, k.label), i, out);
    });
    src.addEventListener("input", soon); src.addEventListener("change", () => again());
    src.addEventListener("keydown", e => { if (e.key === "Tab" && !e.shiftKey && !e.ctrlKey) { e.preventDefault(); src.setRangeText("    ", src.selectionStart, src.selectionEnd, "end"); soon(); } });
    name.addEventListener("change", store);
    right.append(el("div.tools", {}, name, saved, el("button.link.danger", { style: "margin-left:auto", onclick: guard(async () => { clearTimeout(t); await call("dropShader", { Name: last }); toast(last + " removed from your mod"); await again(""); }) }, "Remove")),
      knobs, src, el("p.note", {}, "This is HLSL for shader model 3. A number followed by // 0 to 1 gets a slider. Shaders run from top to bottom of the list, then those of later mods."),
      cur.water && D.mine.filter(s => s.water).at(-1) !== cur ? el("div.report.warn", {}, el("p", {}, `Only one water shader runs, the last in the list. That is ${D.mine.filter(s => s.water).at(-1).title}, so this one rests.`)) : "",
      cur.depth ? el("p.note", {}, "This one reads the depth of the scene and runs before menus are drawn. The first time, press Apply to game and start the game again. The game's own anti-aliasing is off while it is in use, so add Smooth edges if you miss it.") : "",
      cur.world ? el("p.note", {}, "This one works on things in the game and not on the picture. The first time, press Apply to game and start the game again. After that the sliders work while the game runs.") : "");
  } else right.append(el("p.note", {}, "Shaders run over the finished picture, menus included: colours, sharper detail, comic outlines or something of your own. Bloom, Ambient occlusion and God rays use the depth of the scene and leave menus as they are. They are part of your mod, so you can share them."));

  const on = el("input", { type: "checkbox", checked: D.runtime.on, onchange: guard(async () => { await call("runtime", { On: on.checked }); toast("Press Apply to game to put this into effect"); await again(); }) });
  $("#page").replaceChildren(el("div.tools", {}, el("h1", { style: "margin-right:auto" }, "Shaders"), el("label", {}, on, " Use the runtime layer")),
    el("p.note", { style: "margin-bottom:12px" }, "Press F9 in the game to turn shaders off and on and compare. The runtime layer is a file named d3d9.dll beside the game. It is only there while a mod has shaders or textures. If the game does not start with it, untick it here and apply."),
    state, el("div.saves.gap", {}, left, right));
  clearInterval(watch); // what the running game says about the shaders
  watch = setInterval(async () => {
    if (page !== "shaders") return clearInterval(watch);
    try { status((await (await fetch("/api/state")).json()).runtime); } catch { clearInterval(watch); }
  }, 2000);
}

/* ----------------------------------------------------------- scripts */
let script = "", scriptFind = { q: "", kind: "", on: false }, drafts = {};
const scriptHelp = [
  ["if (GetPC(\"PC_Tal\") == who) { … } else { … }", "A choice. && is and, || is or, ! is not."],
  ["while (IsTalking()) { wait; }", "A loop. break; leaves it, continue; starts its next round. A loop without wait; or sleep(…); in it stops the game."],
  ["wait;", "Lets the game run until the next frame."],
  ["wait until (IsTalking() == false);", "Waits as long as it takes."],
  ["sleep(2.5);", "Waits this many seconds."],
  ["number n = 5;", "Makes a variable. The types are number, string, resource, bool and pointer."],
  ["\"PC_Tal\"  <A003_WALK>", "A text, and the name of a resource such as a model, an animation or a place."],
  ["who.GetComponent(CCombat)", "Asks a thing to do something. pointer variables hold things: characters, doors, cameras."],
  ["start Door_Open(who, door);", "Runs another script function at the same time instead of waiting for it."],
  ["valid(who)", "Whether a pointer still points to something."]];

/* A text with line numbers that is checked while one types. What is not saved
   stays in drafts until the program closes. */
function codeBox({ key, text, mine, closed, label, tab, check, save }) {
  const src = el("textarea.src", { value: drafts[key] ?? text, spellcheck: false, wrap: "off", "aria-label": label, readOnly: !!closed }), nums = el("pre.nums", { "aria-hidden": "true" });
  const state = el("span.note", { role: "status" }), wrong = el("div", { role: "alert" });
  let t = 0;
  const go = el("button.main", { onclick: guard(async () => { clearTimeout(t); if (await ensureMod()) await save(src.value); }) }, "Save to mod");
  const count = () => { nums.textContent = Array.from({ length: src.value.split("\n").length }, (_, i) => i + 1).join("\n"); nums.scrollTop = src.scrollTop; };
  const say = () => { const c = src.value !== text; go.disabled = !c; state.textContent = c ? "Not saved yet" : mine ? "Changed in this mod" : ""; };
  const look = guard(async () => {
    const now = src.value, r = await check(now);
    if (now !== src.value) return;
    const m = /^line (\d+): (.*)$/s.exec(r.error || "");
    wrong.replaceChildren(...(r.error ? [el("div.report.bad", {}, el("p", {}, m ? el("button.link", { onclick: () => {
      const l = src.value.split("\n"), a = l.slice(0, m[1] - 1).join("\n").length + (m[1] > 1 ? 1 : 0);
      src.focus(); src.setSelectionRange(a, a + (l[m[1] - 1] || "").length); src.scrollTop = Math.max(0, (m[1] - 6) * 19.5);
    } }, "Line " + m[1]) : "", m ? ": " + m[2] : r.error))] : []));
  });
  const typed = () => { if (src.value === text) delete drafts[key]; else drafts[key] = src.value; say(); count(); clearTimeout(t); t = setTimeout(look, 500); };
  src.addEventListener("input", typed);
  src.addEventListener("scroll", () => { nums.scrollTop = src.scrollTop; });
  src.addEventListener("keydown", e => {
    if (e.key === "Tab" && !e.shiftKey && !e.ctrlKey) { e.preventDefault(); src.setRangeText(tab, src.selectionStart, src.selectionEnd, "end"); typed(); }
    if (e.key === "s" && (e.ctrlKey || e.metaKey)) { e.preventDefault(); if (!go.disabled) go.click(); }
  });
  say(); count(); if (drafts[key] !== undefined) look();
  return { src, save: go, state, parts: [wrong, el("div.code", {}, nums, src)] };
}

async function scriptsPage() {
  const left = el("div.stack"), right = el("div.stack");
  const q = el("input", { type: "search", value: scriptFind.q, placeholder: "Find a function", "aria-label": "Find a function", spellcheck: false });
  const kind = el("select", { "aria-label": "Which functions" }, [["", "Script functions"], ["program", "Functions of the program"]].map(([v, t]) => el("option", { value: v, selected: v === scriptFind.kind }, t)));
  const on = el("input", { type: "checkbox", checked: scriptFind.on });
  const own = el("div.stack"), hits = el("div.stack");
  const open = guard(async n => { script = n; await view(); left.querySelectorAll(".file").forEach(b => b.dataset.n === n ? b.setAttribute("aria-current", "true") : b.removeAttribute("aria-current")); });
  const row = (r, i, all) => el("button.file" + (r.mine ? ".mine" : ""), { "data-n": r.name, "aria-current": r.name === script ? "true" : null, title: r.head, onclick: () => open(r.name) },
    el("span", {}, all.filter(o => o.head.split("(")[0] === r.head.split("(")[0]).length > 1 ? r.head : r.name.split("|")[0], r.line && el("small", {}, r.line)), (r.mods || []).length > 0 && byMods(r.mods));
  let turn = 0;
  const list = async () => {
    const my = ++turn;
    scriptFind = { q: q.value, kind: kind.value, on: on.checked };
    on.closest("label").hidden = kind.value !== "";
    const D = await call("scripts", { Q: q.value, Cat: kind.value, On: on.checked });
    if (my !== turn) return false;
    if (D.missing) { left.replaceChildren(el("p.note", {}, D.missing + ".")); return false; }
    const kept = D.mine || [], theirs = D.others || [];
    own.replaceChildren(...[kept.length > 0 && el("h3", {}, "Changed in this mod"), kept.length > 0 && el("div.list", {}, kept.map(row)), theirs.length > 0 && el("h3", {}, "New in other mods"), theirs.length > 0 && el("div.list", {}, theirs.map(row))].filter(Boolean));
    hits.replaceChildren(D.rows.length ? el("div.list.scripts", { "aria-label": "Functions" }, D.rows.map(row)) : el("p.note", {}, "Nothing found."),
      el("p.note", {}, D.total > D.rows.length ? `The first ${D.rows.length} of ${D.total}. Type part of a name to see fewer.` : plural(D.total, "function")));
    return true;
  };
  let t = 0;
  q.addEventListener("input", () => { clearTimeout(t); t = setTimeout(guard(list), 200); });
  kind.addEventListener("change", guard(list)); on.addEventListener("change", guard(list));

  const editor = (name, text, V) => {
    const E = codeBox({ key: name, text, mine: V.mine, closed: V.closed, label: "Code of the function", tab: "    ",
      check: src => call("checkScript", { Name: name, Src: src }),
      save: async src => {
        const r = await call("putScript", { Name: name, Src: src });
        delete drafts[name]; script = r.name;
        await refresh(); toast(r.same ? "This is the original, so the mod holds nothing for it" : "Saved to your mod"); await list(); await view();
      } });
    E.src.addEventListener("click", guard(async e => { // Ctrl and click follows a name
      if (!e.ctrlKey && !e.metaKey) return;
      const v = E.src.value; let a = E.src.selectionStart, b = a;
      while (a > 0 && /\w/.test(v[a - 1])) a--;
      while (b < v.length && /\w/.test(v[b])) b++;
      const w = v.slice(a, b); if (!w) return;
      const same = r => r.name.split("|")[0].toLowerCase() === w.toLowerCase();
      for (const k of ["", "program"]) {
        const D = await call("scripts", { Q: w, Cat: k, On: false }), f = (D.mine || []).find(same) || D.rows.find(same);
        if (f) return open(f.name);
      }
    }));
    return E;
  };

  const view = async () => {
    if (script === "") return right.replaceChildren(el("p.note", {}, "Scripts run the story: what people say, what happens at a door or a trigger, cutscenes, quests and fights. Choose a function to read it, change it and save it to your mod. The game uses it after Apply to game and a new start."), el("p.note", {}, "A mod that changes a function brings the whole function, so two mods cannot both change the same one. The conflict checker shows when they try."), helpBox(true));
    const fresh = script === "+", V = fresh ? {} : await call("script", { Name: script });
    if (V.builtin) return right.replaceChildren(el("h2.fn", {}, V.head), el("p.note", {}, "This one is part of the game program, so it can be called but not changed. The game only keeps the types of its arguments."), users(V));
    const E = editor(script, fresh ? "void My_Function(pointer who)\n{\n    \n}\n" : V.src ?? V.original ?? "", V);
    if (fresh) E.save.disabled = false;
    right.replaceChildren(...[el("div.tools", {}, el("h2.fn", {}, fresh ? "New function" : V.name.split("|")[0]), E.state, E.save,
      V.mine && el("button.link.danger", { onclick: guard(async () => { await call("dropScript", { Name: script }); delete drafts[script]; if (V.original === undefined) script = ""; await refresh(); toast(V.original === undefined ? "Function removed from your mod" : "Back to the original"); await list(); await view(); }) }, V.original === undefined ? "Remove" : "Back to original"),
      !V.mine && drafts[script] !== undefined && !fresh && el("button.link.danger", { onclick: () => { delete drafts[script]; view(); } }, "Discard changes")),
      V.closed && el("div.report.warn", {}, el("p", {}, V.closed)),
      (V.mods || []).length > 0 && el("p.note", {}, "Another mod changes this function too: ", V.mods.join(", ") + ". The one further down the list of mods counts."),
      ...E.parts,
      fresh ? el("p.note", {}, "Give it a name of its own, then call it from another function: My_Function(who);") : users(V),
      V.mine && V.original !== undefined && el("details", {}, el("summary", {}, "The original"), el("pre.report", {}, V.original)),
      helpBox(false)].filter(Boolean));
  };
  const users = V => V.users ? el("details", { open: V.users < 6 }, el("summary", {}, `Called in ${plural(V.users, "function")}`), el("div.names", {}, V.usedBy.map(n => el("button.link", { onclick: () => open(n) }, n.split("|")[0])), V.users > V.usedBy.length && el("span.note", {}, `and ${V.users - V.usedBy.length} more`))) : el("p.note", {}, "No script calls it by name. The game starts such functions itself, for example when a level loads or somebody walks into a trigger.");
  const helpBox = isOpen => el("details", { open: isOpen }, el("summary", {}, "How the language works"), el("dl.lang", {}, scriptHelp.flatMap(([c, d]) => [el("dt", {}, c), el("dd", {}, d)])),
    el("p.note", {}, "Hold Ctrl and click a name in the code to go to that function. Upper and lower case make no difference in names."));

  left.append(el("button.plain", { onclick: () => open("+") }, "New function"), q, kind, el("label", {}, on, " Search inside the code too"), own, hits);
  $("#page").replaceChildren(el("div.tools", {}, el("h1", {}, "Scripts")), el("div.saves.gap.scriptpage", {}, left, right));
  if (await list()) await view();
}

/* Shapes of a screen, and the usual sizes of each. */
const SHAPES = [
  ["16:9", [[1280, 720], [1366, 768], [1600, 900], [1920, 1080], [2560, 1440], [3200, 1800], [3840, 2160], [5120, 2880], [7680, 4320]], 1.77, 1.785],
  ["16:10", [[1280, 800], [1440, 900], [1680, 1050], [1920, 1200], [2560, 1600], [2880, 1800], [3840, 2400]], 1.59, 1.61],
  ["21:9", [[2560, 1080], [3440, 1440], [3840, 1600], [5120, 2160]], 2.3, 2.45],
  ["32:9", [[3840, 1080], [5120, 1440], [7680, 2160]], 3.5, 3.6],
  ["3:2", [[2160, 1440], [2256, 1504], [2736, 1824], [3000, 2000]], 1.49, 1.51],
  ["4:3", [[640, 480], [800, 600], [1024, 768], [1152, 864], [1280, 960], [1400, 1050], [1600, 1200], [2048, 1536]], 1.32, 1.34],
  ["5:4", [[1280, 1024], [2560, 2048]], 1.24, 1.26]];
const shapeOf = (w, h) => (SHAPES.find(([, , lo, hi]) => w / h >= lo && w / h <= hi) || [""])[0];
/* With display scaling the browser's numbers can be off by a pixel or two. */
function thisScreen() {
  const w = Math.round(screen.width * devicePixelRatio), h = Math.round(screen.height * devicePixelRatio);
  return SHAPES.flatMap(s => s[1]).find(([a, b]) => Math.abs(a - w) < 3 && Math.abs(b - h) < 3) || [w, h];
}

/* ------------------------------------------------------------- setup */
function setupPage() {
  $("#page").replaceChildren(el("div.stack", { style: "max-width:640px;margin:8vh auto" }, el("h1", {}, "Where is Sudeki installed?"),
    S.error && el("p", { style: "color:var(--bad)" }, S.error),
    ...(S.found || []).map(d => el("button.plain", { style: "text-align:left", onclick: () => openDir(d) }, d)),
    el("p.note", {}, (S.found || []).length ? "Choose a folder found on this computer, or pick another." : "Choose the folder that holds Sudeki.exe and SOLData.baf. In Steam: right-click the game, Manage, Browse local files. In GOG Galaxy: Manage installation, Show folder. From a disc: the folder you installed it to."),
    el("div", {}, el("button.main", { onclick: folderDialog }, "Choose folder"))));
}
const openDir = guard(async d => { await call("open", { Dir: d }); await refresh(); show(); });
async function folderDialog() {
  const p = await pickPath(false), sums = el("div");
  const extra = S.dir && el("div.stack", {}, el("p.note", {}, "Now open: " + S.dir + (S.edition ? `, the ${S.edition} version` : ", a disc or other edition")), el("p.note", {}, S.base === "ok" ? (S.otherData ? "The data of this edition are kept as the original and used for every comparison. " : "The original game data are kept and used for every comparison. ") : "No original game data are kept. ", el("button.link", { type: "button", onclick: () => chooseOriginal() }, S.base === "ok" ? "Choose another original" : "Choose an original")), el("div", {}, el("button.plain", { type: "button", onclick: guard(async () => {
    sums.textContent = "Reading the files";
    const r = await call("verify");
    sums.replaceChildren(el("ul", {}, Object.entries(r).map(([f, v]) => el("li", {}, `${f}: ${v === "unknown" ? "not a version this program knows. It may be another edition, or already modified" : v === "missing" ? "missing" : "original"}`))));
  }) }, "Check that the originals are unmodified")), sums);
  p.at.value = S.dir || "";
  if (await dialog("Game folder", el("div.stack", {}, extra, p.body), "Open folder", () => call("open", { Dir: p.at.value }))) { await refresh(); show(); }
}

/* Starts the game from any page, in a level with these heroes if there are some. */
let beforeStart = null; // on the Launcher page: saves what is chosen there
async function startGame(level, who) {
  if (S.pending && await dialog("Your latest mod changes are not in the game yet", el("p", {}, "Apply them before starting?"), "Apply changes", () => call("apply").then(r => { if (r.errors.length) throw new Error(r.errors[0].message); }))) await refresh();
  if (beforeStart) await beforeStart();
  await call("launch", { ID: level, Glob: who }); toast("Starting Sudeki");
}

function show() {
  beforeStart = null;
  const pg = $("#page");
  pg.ondrop = pg.ondragover = pg.ondragleave = null;
  if (!S.dir) return setupPage();
  document.querySelectorAll("#rail [data-page]").forEach(b => b.dataset.page === page ? b.setAttribute("aria-current", "page") : b.removeAttribute("aria-current"));
  $("#bar").classList.toggle("away", page === "saves");
  ({ data: dataPage, mods: modsPage, scripts: guard(scriptsPage), shaders: guard(shadersPage), saves: guard(savesPage), play: guard(playPage) })[page]();
}
document.querySelectorAll("#rail [data-page]").forEach(b => b.addEventListener("click", guard(async () => { page = b.dataset.page; await refresh(); show(); $("#page").scrollTop = 0; })));
$("#folderBtn").addEventListener("click", folderDialog);
const dark = () => document.documentElement.classList.contains("dark"), theme = $("#themeBtn");
const themeText = () => { theme.textContent = dark() ? "Light mode" : "Dark mode"; };
theme.removeAttribute("aria-pressed"); themeText();
theme.addEventListener("click", guard(async () => { document.documentElement.classList.toggle("dark"); themeText(); await call("theme", { On: dark() }); }));
$("#newMod").addEventListener("click", async () => { if (await newMod()) show(); });
$("#editing").addEventListener("change", guard(async e => { await call("editMod", { ID: e.target.value }); await refresh(); show(); }));
$("#apply").addEventListener("click", guard(async () => {
  const r = await call("apply");
  await refresh();
  if (r.errors.length || r.counts.open) { page = "mods"; show(); checker($("#page .stack.gap"))(r); }
  const did = [(r.files > 0 || r.values > 0) && `${r.values} values in ${r.files} game files`, r.sounds > 0 && r.sounds + " sounds", r.shaders > 0 && plural(r.shaders, "shader"), r.scripts > 0 && plural(r.scripts, "script function"), S.programChanges > 0 && plural(S.programChanges, "change") + " to the game program"].filter(Boolean);
  toast(r.errors.length ? "Nothing was applied: some changes need fixing" : did.length ? "Applied: " + did.join(", ") : "The game is back to its original data", r.errors.length > 0);
  if (r.note) toast(r.note, true);
  if (page === "shaders" || page === "play") show();
}));
$("#start").addEventListener("click", guard(() => startGame("", [])));
if (window.EventSource) new EventSource("/api/alive");
guard(async () => { await refresh(); show(); })();
