"use strict";
/* The page with the models: a list, a look at each, and what can be changed:
   parts made larger or moved, another model of the game in its place, or a
   shape from another program. */

let modelNow = "", modelGroup = "People and monsters";
async function modelTab(body) {
  body.replaceChildren(el("p.note", {}, "Looking through the game for models. This takes a moment the first time."));
  let list = (await call("models")).models;
  if (tab !== "model") return;
  if (!list.length) { body.replaceChildren(el("p.note", {}, "No models were found in the game's archive.")); return; }
  const groups = ["People and monsters", "Weapons", "Items", "Objects", "Effects"].filter(g => list.some(m => m.group === g));
  if (!groups.includes(modelGroup)) modelGroup = groups[0];
  const group = el("select", { "aria-label": "Kind of model", onchange: () => { modelGroup = group.value; fill(); } }, groups.map(g => el("option", { value: g }, `${g} (${list.filter(m => m.group === g).length})`)), el("option", { value: "" }, `All (${list.length})`));
  group.value = modelGroup;
  const rows = el("div.list.scroll"), note = el("span.note"), view = el("div.stageBox"), split = el("div.split.stageSplit", {}, rows, view);
  const find = searchBox(() => fill(), "Search models, such as sword"), key = othersBox(() => fill());
  body.replaceChildren(el("div.tools", {}, group, find, ...key.parts, note), split);
  key.set([...new Set(list.flatMap(m => m.mods || []))]);

  const nice = s => { s = s.replace(/_/g, " ").trim(); return s && s[0].toUpperCase() + s.slice(1); };
  const LIMIT = 400;
  const fill = () => {
    const f = q.trim().toLowerCase().split(/[\s_]+/).filter(Boolean);
    const l = list.filter(m => (!group.value || f.length || m.group === group.value) && f.every(w => (m.name + " " + m.title).toLowerCase().includes(w)));
    note.textContent = f.length ? `${plural(l.length, "model")} in all kinds` : "";
    rows.replaceChildren(...l.slice(0, LIMIT).map(m => {
      const b = el("button.file" + tint(m.mine, has(m.mods)), { title: m.name, onclick: guard(() => open(m.name)) }, el("span", {}, nice(m.title)), m.mine && el("span.dot", {}, "changed"), byMods(m.mods));
      b.dataset.n = m.name;
      return b;
    }), ...(l.length > LIMIT ? [el("p.note", { style: "padding:12px" }, `${l.length - LIMIT} more. Search to find them.`)] : []));
    if (!l.length) rows.replaceChildren(el("p.note", { style: "padding:20px" }, "No model matches."));
    mark();
  };
  const mark = () => rows.querySelectorAll("[data-n]").forEach(b => b.dataset.n === modelNow ? b.setAttribute("aria-current", "true") : b.removeAttribute("aria-current"));

  let M = null, stage, playing = false, time = 0, last = 0, asked = 0, used = [], any = new Set(), kids = [];
  const canvas = el("canvas", { tabIndex: 0, "aria-label": "The model. Drag to turn it, use the wheel to come closer." }), warn = el("p.note"), title = el("h2"), sub = el("small");
  const move = el("select", { "aria-label": "Movement", onchange: guard(() => play()) });
  const by = el("p.by"), changes = el("div.lines"), told = el("div");
  try { stage = new Stage(canvas); } catch (e) { canvas.hidden = true; warn.textContent = "Models cannot be shown because 3D graphics are switched off in the browser that shows this window. Everything else on this page works."; }

  /* ---- parts */
  const bone = el("select", { "aria-label": "Part", onchange: () => parts() });
  const along = el("input", { type: "checkbox", checked: true, onchange: () => parts() });
  const size = el("input", { type: "range", min: .2, max: 3, step: .05, "aria-label": "Size", oninput: () => { sizeNo.value = (+size.value).toFixed(2); }, onchange: guard(() => put("size", size.value)) });
  const sizeNo = el("input.short", { inputMode: "decimal", "aria-label": "Size as a number", onchange: guard(() => put("size", sizeNo.value)) });
  const shift = ["To its left", "Up", "Forward"].map(n => el("input.short", { inputMode: "decimal", "aria-label": n + ", in metres", onchange: guard(() => put("move", shift.map(i => i.value.trim() || "0").join(" "))) }));
  const under = i => [i, ...kids[i].flatMap(under)];
  const ranges = l => { const out = []; for (const i of l) { const p = out[out.length - 1]; if (p && p[1] + 1 === i) p[1] = i; else out.push([i, i]); } return out.map(([a, b]) => a === b ? a : a + "-" + b).join(" "); };
  const which = () => {
    if (bone.value === "all") return "all";
    const i = +bone.value, rest = along.checked ? under(i).slice(1).filter(j => any.has(j)).sort((a, b) => a - b) : [];
    return (i + " " + ranges(rest)).trim();
  };
  const jointsOf = w => w === "all" ? M.joints.map((_, i) => i) : w.split(/\s+/).flatMap(r => { const [a, b] = r.split("-").map(Number); return Array.from({ length: (b ?? a) - a + 1 }, (_, i) => a + i); });
  const lineOf = p => M.lines.find(l => l.path === p)?.value;
  const parts = () => {
    if (!M) return;
    const w = which(), s = lineOf("size " + w), m = (lineOf("move " + w) || "0 0 0").split(/\s+/);
    size.value = s ? +s.split(/\s+/)[0] : 1; sizeNo.value = s || "1";
    shift.forEach((i, k) => i.value = m[k] || "0");
    along.closest("label").hidden = bone.value === "all" || !kids[+bone.value]?.length;
    stage?.mark(w === "all" ? null : jointsOf(w));
  };
  const put = async (what, v) => {
    v = v.trim().replace(/,/g, ".");
    if (!await ensureMod()) return parts();
    const same = what === "size" ? v.split(/\s+/).every(x => +x === 1) : v.split(/\s+/).every(x => +x === 0);
    try { await call("modelLine", { Name: modelNow, Path: what + " " + which(), Value: same ? "" : v }); } finally { await again(); }
  };
  const boneName = i => { const n = M.joints[i]?.name || "Bone " + i; return n.startsWith("#") ? "Bone " + i : nice(n.replace(/_?bound(?=_)/i, "").replace(/([a-z])([A-Z])/g, "$1 $2").replace(/_{2,}/g, "_")); };
  const tellLine = l => {
    const [what, ...r] = l.path.split(" "), w = r.join(" ");
    if (what === "like") return "Looks like " + nice(l.value.replace(/\.hom$/i, ""));
    if (what === "from") return "Has a shape of its own, " + l.value.split("/").pop();
    const j = jointsOf(w), who = w === "all" ? "The whole model" : boneName(j[0]) + (j.length > 1 ? " and what hangs on it" : "");
    return what === "size" ? `${who}: ${l.value.split(/\s+/).join(" by ")} times the size` : `${who}: moved by ${l.value.split(/\s+/).join(", ")}`;
  };

  /* ---- whole models */
  const file = el("input", { type: "file", accept: ".glb,model/gltf-binary", hidden: true, onchange: guard(async () => {
    const f = file.files[0]; file.value = "";
    if (!f || !await ensureMod()) return;
    const r = await call("putModel?name=" + encodeURIComponent(modelNow), null, f);
    await again();
    told.replaceChildren(...(r.notes?.length ? [el("div.report.bad", {}, el("h3", {}, "The shape is in, but look at this"), r.notes.map(n => el("p", {}, n[0].toUpperCase() + n.slice(1) + ".")))] : []));
    toast("The new shape is in your mod. Press Apply to game to put it into the game.");
  }) });
  const save = el("a.btn", { download: "" }, "Save for Blender");
  const swap = guard(async () => {
    let pick = "";
    const g = el("select", { "aria-label": "Kind of model", onchange: () => show() }, groups.map(x => el("option", { value: x }, x)), el("option", { value: "" }, "All")), f = el("input", { type: "search", placeholder: "Search", oninput: () => show() }), l = el("div.list.scroll", { style: "height:44vh" });
    g.value = list.find(m => m.name === modelNow)?.group || "";
    const show = () => {
      const w = f.value.toLowerCase().split(/[\s_]+/).filter(Boolean);
      l.replaceChildren(...list.filter(m => m.name !== modelNow && (!g.value || m.group === g.value) && w.every(x => (m.name + " " + m.title).toLowerCase().includes(x))).slice(0, 300).map(m => { const b = el("button.file", { type: "button", title: m.name, onclick: () => { pick = m.name; l.querySelectorAll("[aria-current]").forEach(x => x.removeAttribute("aria-current")); b.setAttribute("aria-current", "true"); } }, el("span", {}, nice(m.title))); if (m.name === pick) b.setAttribute("aria-current", "true"); return b; }));
    };
    show();
    if (!await ensureMod()) return;
    await dialog("Use another model of the game", el("div.stack", {}, el("p", {}, `What should be shown instead of ${title.textContent}? Weapons go well with weapons. People only move properly with the model of somebody who has the same skeleton.`), el("div.pair", {}, g, f), l), "Use this one", async () => {
      if (!pick) throw new Error("Choose a model first");
      await call("modelLine", { Name: modelNow, Path: "like", Value: pick });
      await again();
    });
  });
  const undo = el("button.link", { onclick: guard(async () => { await call("dropModel", { Name: modelNow }); told.replaceChildren(); await again(); }) }, "Back to the original");

  const parts_ = el("div");
  const skel = el("p.note", {}, "This changes the skin and not the skeleton. To make somebody taller, smaller or longer in the arms, with everything they wear and hold, change the skeleton on the ", el("button.link", { onclick: () => { if (M?.set) animWho = M.set; tab = "anim"; q = ""; dataPage(); } }, "Animations page"), ".");
  view.replaceChildren(el("header", {}, el("div", {}, title, sub), move), by, el("div.stage.short", {}, canvas, warn),
    parts_);
  parts_.append(el("div.tools", {}, save, el("button.plain", { onclick: () => file.click() }, "Bring in a changed shape"), el("button.plain", { onclick: swap }, "Swap with another model"), undo, file), told,
    el("h3", {}, "Make parts larger or move them"),
    el("div.parts", {}, el("span", {}, "Part"), el("div.trio", {}, bone, el("label", {}, along, "With all that hangs on it")),
      el("span", {}, "Size"), el("span.slide", {}, size, sizeNo), el("span", {}, "Move, in metres"), el("span.trio", {}, shift.map((i, k) => el("label", {}, ["Left", "Up", "Forward"][k], i)))),
    skel, changes,
    el("details.how", {}, el("summary", {}, "How to change a model in Blender"), el("ol", {}, ["Press Save for Blender. In Blender (free, blender.org) choose File, Import, glTF 2.0 and open the file.",
      "Change the shape. New parts have to be joined to the model (Ctrl+J). Keep the names of the materials, as they say which texture goes where, and the names of the bones.",
      "Choose File, Export, glTF 2.0 with the format glTF Binary (.glb), and leave compression off.",
      "Press Bring in a changed shape and choose that file. Look at it here, then apply it to the game."].map(t => el("li", {}, t))),
      el("p.note", {}, "Parts without bones, such as something new you built, move with what is closest to them. The game has two bones for each point at most, so the two strongest count. Textures are changed on the Textures page. Names with HR and LR are the same person in fine and in coarse, for close up and far away, so change both.")));

  let ink = [.5, .5, .5];
  const tick = now => {
    if (tab !== "model" || !canvas.isConnected) { stage?.end(); return; }
    requestAnimationFrame(tick);
    const dt = Math.min((now - last) / 1000, .1); last = now;
    if (!stage || !M || document.hidden) return;
    const z = canvas.clientWidth + "x" + canvas.clientHeight;
    if (playing) { time += dt; const l = (stage.count - 1) / FPS; if (time > l) time = l > 0 ? time % l : 0; }
    else if (!stage.dirty && stage.size === z) return;
    stage.dirty = false; stage.size = z;
    const c = getComputedStyle(view).color.match(/[\d.]+/g); if (c) ink = c.slice(0, 3).map(v => v / 255);
    stage.draw(time, ink);
  };
  const play = async keep => {
    if (!stage || !M) return;
    const n = ++asked, v = move.value;
    if (!v) { playing = false; time = 0; stage.motion(new Float32Array(bytes64(M.stand).buffer)); }
    else {
      const r = await fetch(`/api/animation?name=${encodeURIComponent(M.set)}&n=${v}`);
      if (!r.ok) throw new Error((await r.json()).error || "This animation could not be read");
      const d = new Float32Array(await r.arrayBuffer());
      if (n !== asked || tab !== "model") return;
      stage.motion(d); playing = true; if (!keep) time = 0;
    }
    if (!keep) { const z = stage.zoom; stage.frame(); stage.zoom = z; }
  };
  const load = async (name, keep) => {
    const r = await call("model", { Name: name });
    if (tab !== "model" || name !== modelNow) return;
    M = r;
    title.textContent = nice(name.replace(/\.hom$/i, "")); sub.textContent = `${(bytes64(M.body.faces).length / 12).toLocaleString("en")} triangles, ${M.body.corners.toLocaleString("en")} points, ${plural(M.bones, "bone")}, ${plural(M.materials, "material")}`;
    by.textContent = has(M.others) ? "Also changed by " + M.others.join(", ") : ""; by.hidden = !has(M.others);
    save.href = "/api/model?name=" + encodeURIComponent(name);
    undo.hidden = !M.lines.length; skel.hidden = !M.set;
    kids = M.joints.map(() => []); M.joints.forEach((j, i) => { if (j.parent >= 0) kids[j.parent].push(i); });
    const J = new Uint16Array(bytes64(M.body.joint).buffer), W = bytes64(M.body.weight), n = new Map();
    any = new Set();
    W.forEach((w, i) => { if (w) any.add(J[i]); if (w > 40) n.set(J[i], (n.get(J[i]) || 0) + 1); });
    used = [...n.keys()].sort((a, b) => a - b);
    const was = bone.value;
    bone.replaceChildren(...(M.bones < 4 ? [el("option", { value: "all" }, "The whole model")] : []), ...(used.length > 1 || M.bones >= 4 ? used.map(i => el("option", { value: i }, boneName(i))) : []));
    if (keep && [...bone.options].some(o => o.value === was)) bone.value = was;
    else if (M.bones >= 4) { // begin with the head, and with the neck where more than the skull hangs on that
      let h = used.find(i => /skull|head/i.test(M.joints[i].name) && !/hair|fore/i.test(M.joints[i].name));
      if (h !== undefined) { const p = M.joints[h].parent; if (/neck/i.test(M.joints[p]?.name || "")) h = p; if ([...bone.options].some(o => +o.value === h)) bone.value = h; }
    }
    changes.replaceChildren(...(M.lines.length ? [el("h3", {}, "Changes in your mod"), ...M.lines.map(l => el("p.changeline", {}, tellLine(l) + " ", el("button.link", { onclick: guard(async () => { if (l.path === "from") { await call("modelLine", { Name: modelNow, Path: "from", Value: "" }); } else await call("modelLine", { Name: modelNow, Path: l.path, Value: "" }); await again(); }) }, "Undo")))] : []));
    if (!keep) {
      const some = (M.motions || []).map((m, i) => ({ m, i })).filter(x => x.m.len > 5);
      move.replaceChildren(el("option", { value: "" }, "Standing still"), ...some.map(x => el("option", { value: x.i }, animName(x.m.name))));
      move.hidden = !some.length; move.value = "";
    }
    if (stage) {
      const at = stage.at, tall = stage.tall;
      stage.skeleton(M.joints); stage.body(M.body);
      await play(keep);
      if (keep) { stage.at = at; stage.tall = tall; }
    }
    parts();
  };
  const open = async name => { modelNow = name; told.replaceChildren(); mark(); stage?.motion(null);
    try { await load(name, false); parts_.hidden = false; }
    catch (e) { if (name !== modelNow) return; M = null; title.textContent = nice(name.replace(/\.hom$/i, "")); sub.textContent = "This model cannot be changed here: " + e.message; parts_.hidden = true; if (stage) stage.dirty = true; }
  };
  const again = async () => {
    await refresh();
    list = (await call("models")).models;
    if (tab !== "model") return;
    fill(); await load(modelNow, true);
  };
  let drag = null;
  canvas.onpointerdown = e => { drag = [e.clientX, e.clientY]; canvas.setPointerCapture(e.pointerId); };
  canvas.onpointermove = e => { if (!drag || !stage) return; stage.yaw -= (e.clientX - drag[0]) * .01; stage.pitch = Math.min(Math.max(stage.pitch + (e.clientY - drag[1]) * .008, -1.5), 1.5); drag = [e.clientX, e.clientY]; stage.dirty = true; };
  canvas.onpointerup = canvas.onpointercancel = () => drag = null;
  canvas.addEventListener("wheel", e => { e.preventDefault(); if (stage) { stage.zoom = Math.min(Math.max(stage.zoom * Math.exp(-e.deltaY * .0012), .3), 12); stage.dirty = true; } }, { passive: false });
  canvas.ondblclick = () => { if (stage) { stage.yaw = .55; stage.pitch = .12; stage.zoom = 1; stage.dirty = true; } };
  canvas.onkeydown = e => { const k = { ArrowLeft: ["yaw", .15], ArrowRight: ["yaw", -.15], ArrowUp: ["pitch", .1], ArrowDown: ["pitch", -.1] }[e.key]; if (!k || !stage) return; stage[k[0]] += k[1]; stage.dirty = true; e.preventDefault(); };
  requestAnimationFrame(t => { last = t; tick(t); });
  fill();
  const first = list.find(m => m.name === modelNow) || list.find(m => m.group === modelGroup && /^(buki|pc_buki)/i.test(m.title)) || list.find(m => m.group === modelGroup) || list[0];
  await open(first.name);
}
