"use strict";
/* The page on how monsters, bosses and companions decide what to do: the list
   of behaviours each has, and ready-made changes for one or all of them. */

const AI_STATES = {
  IdleWait: ["Wait", "Stands and looks for somebody to fight."], IdleWaitOnSpot: ["Wait on the spot", "Stays exactly where it is."], IdleWander: ["Wander", "Walks about without an aim."], IdlePatrol: ["Patrol", "Walks along its route."], IdleFormation: ["Keep in formation", "Goes along with its leader."],
  AwareIdle: ["Watch", "Has seen somebody, and stays."], AwareCloseIn: ["Come closer", "Walks up to the one it has seen."], AwareForceIn: ["Push in", "Goes in although others are already there."], AwareBargeThrough: ["Barge through", "Pushes others aside to get to a hero."], AwareBackOff: ["Step back", "Keeps away from the fight."], AwareWatchCombat: ["Watch the fight", "Stands around while others attack."], AwareRouted: ["Run away", "Flees before the fight."], AwareActiveBlock: ["Guard itself", "Blocks while it comes closer."],
  CombatMeleeAttack: ["Attack close up", "Hits with one of its combos."], CombatMissileAttack: ["Attack from afar", "Shoots or throws."], CombatDoubleAttack: ["Double attack", "Attacks together with another."], CombatCloseIn: ["Close in", "Steps up to the one it fights."], CombatOnGuard: ["Stay on guard", "Keeps its distance and waits for a chance."], CombatBackOff: ["Back off", "Steps back from the one it fights."], CombatActiveBlock: ["Block", "Holds up its guard."], CombatIdle: ["Pause", "Does nothing for a moment."], CombatFlee: ["Flee", "Runs from the fight."], CombatRouted: ["Run away", "Gives up and flees."], CombatCancelTarget: ["Change target", "Lets go of the one it fights."], CombatSuicide: ["Blow itself up", "Destroys itself when it is weak."], CombatTeleportIn: ["Teleport in", "Appears next to the one it fights."],
  UseItemLowHealth: ["Use an item when weak", "Heals or strengthens itself."], UseScript: ["Run a script", "Does what a script says."], BossAttack: ["Boss attack", ""], BossAttackMissile: ["Boss attack from afar", ""], BossScript: ["Boss script", "Does what a script says."], BossKrenLaser: ["Laser", ""],
  "Focused Attack": ["Attack", "Goes for one enemy after the other."], Support: ["Support", "Helps where another hero fights."], Retreat: ["Retreat", "Gets out of the fight."], Formation: ["Stay with you", "Keeps close to the hero you play."], NPCSheepFlee: ["Run off", "Runs when somebody comes too close."],
};
const AI_FIELDS = {
  "Weight": ["How often", ""], "Fallthrough chance": ["Chance to be passed over", "From 0 to 1. 0.5 leaves it out half the time."], "Timeout": ["Longest time", "Seconds. 0 means until it is done."], "Cooldown": ["Rest afterwards", "Seconds before it can be chosen again."],
  "Target mode": ["Whom it goes for", ""], "Attack range": ["Sees heroes within", "Metres."], "Threat range": ["Notices threats within", "Metres."], "Max attackers on target": ["How many may attack one hero", "-1 or 255 means no limit."], "Max ranged attackers on target": ["How many may shoot at one hero", "-1 or 255 means no limit."],
  "Ignore lead PC?": ["Leaves the hero you play alone", ""], "Same sector targets?": ["Only heroes in the same part of the map", ""], "Offset": ["Distance it keeps", "Metres."], "Target offset": ["Distance it keeps", "Metres."], "Guard offset": ["Distance it keeps", "Metres."], "Min offset": ["From this distance", "Metres."], "Max offset": ["Up to this distance", "Metres."],
  "Evict mode": ["Who has to make room", ""], "Attack combo": ["Which of its combos", "By number."], "Fix facing": ["Does not turn meanwhile", ""], "HealthLevel": ["When its health is below", "1 is full health."], "Health Level": ["When its health is below", "1 is full health."], "NumUses": ["How many times", "-1 means always."], "Flee Offset": ["Runs when closer than", "Metres."], "Safe Offset": ["Stops when farther than", "Metres."], "Max retreat offset": ["How far it retreats", "Metres."],
  "Min attack cooldown": ["Shortest pause between attacks", "Seconds."], "Max attack cooldown": ["Longest pause between attacks", "Seconds."], "Min fire offset": ["Shoots from this distance", "Metres."], "Max fire offset": ["Shoots up to this distance", "Metres."],
  "AI state machine type": ["How it chooses", ""], "Counter chance": ["Counters your attack", "Chance from 0 to 1."], "Repost chance": ["Strikes back after a block", "Chance from 0 to 1."], "Counter weight: block": ["Countering: blocks", "Compared with the other two."], "Counter weight: dodge": ["Countering: dodges", "Compared with the other two."], "Counter weight: first strike": ["Countering: strikes first", "Compared with the other two."], "Threat": ["How dangerous it counts as", "From 0 to 1."], "Is Ranged Attacker?": ["Fights from afar", ""], "Path find radius": ["Room it needs to walk", "Metres."], "Range": ["Reach", "Metres."],
};
const AI_CHOOSE = {
  "Weighted Random": "It draws one behaviour at a time from those that are not resting. The larger the share, the more likely.",
  "Weighted Max": "It always takes the behaviour with the largest number that is possible at that moment. So what counts is which number is larger, not by how much.",
  Sequenced: "It goes through its behaviours one after the other. A number only says whether one is used at all: 0 leaves it out.",
  Priority: "It takes the first behaviour in the list that is possible. A number only says whether one is used at all: 0 leaves it out.",
};

let aiNow = "";
async function aiTab(body) {
  body.replaceChildren(el("p.note", {}, "Reading the behaviours of all characters."));
  let L = await call("aiList");
  if (tab !== "ai") return;
  if (!L.rows.length) { body.replaceChildren(el("p.note", {}, "No behaviours were found in this game's files.")); return; }
  const groups = ["Enemies", "Bosses", "Heroes", "Allies"].filter(g => L.rows.some(r => r.group === g));
  const group = el("select", { "aria-label": "Show", onchange: () => fill() }, el("option", { value: "" }, "All"), groups.map(g => el("option", { value: g }, g)));
  const list = el("div.list.scroll"), view = el("div.stageBox.ai"), key = othersBox(() => { fill(); return load(); }), rules = el("div");
  body.replaceChildren(el("div.tools", {}, group, searchBox(() => fill(), "Search"), ...key.parts), rules, el("div.split.stageSplit", {}, list, view));
  key.set([...new Set(L.rows.flatMap(r => r.mods || []))]);
  const fill = () => {
    const f = q.trim().toLowerCase();
    const l = L.rows.filter(r => (!group.value || r.group === group.value) && (r.name + " " + r.entry).toLowerCase().includes(f));
    list.replaceChildren(...l.map(r => { const b = el("button.file" + tint(r.mine > 0, has(r.mods)), { title: r.entry, onclick: guard(async () => { aiNow = r.entry; mark(); await load(); }) }, el("span", {}, r.name, el("small", {}, r.entry.replace(/\.sol$/i, ""))), r.mine > 0 && el("span.dot", {}, r.mine + " changed"), byMods(r.mods)); b.dataset.n = r.entry; return b; }));
    if (!l.length) list.replaceChildren(el("p.note", { style: "padding:20px" }, "Nobody matches."));
    mark();
    const n = L.rules.length;
    rules.replaceChildren(...(n ? [el("details.how", {}, el("summary", {}, `${plural(n, "rule")} for behaviour in your mod`), L.rules.map(r => el("p.changeline", {}, el("b", {}, r.target), " ", r.says)), el("button.link", { onclick: guard(async () => { await call("aiReset", {}); await again(); toast("All changes to behaviour were taken out of your mod."); }) }, "Remove all changes to behaviour"))] : []));
  };
  const mark = () => list.querySelectorAll("[data-n]").forEach(b => b.dataset.n === aiNow ? b.setAttribute("aria-current", "true") : b.removeAttribute("aria-current"));
  const again = async () => { await refresh(); L = await call("aiList"); if (tab !== "ai") return; fill(); await load(); };

  const field = (v, U, redo) => {
    const [name, hint] = AI_FIELDS[v.name] || [v.name, ""], box = el("div.fld" + (v.was !== undefined ? ".changed" : "") + (others && v.mark ? ".other" : ""));
    const e = v.kind === "hex" ? el("code", {}, v.value) : editor(v, U.entry, name, redo);
    if (v.locked) e.disabled = true;
    box.append(...[el("label", {}, name), e, hint && el("span.hint", {}, hint), v.was !== undefined && wasLine(v.was, guard(async () => { await setValue(U.entry, v.path, v.was); await redo(); })), byLine(v.mark)].filter(Boolean));
    return box;
  };
  const load = async () => {
    const U = await call("aiUnit", { Entry: aiNow }), top = view.scrollTop, same = view.dataset.of === aiNow;
    if (tab !== "ai" || U.entry !== aiNow && U.entry.toLowerCase() !== aiNow.toLowerCase()) return;
    const redo = guard(again), hero = U.group === "Heroes", how = U.general.find(v => v.name === "AI state machine type")?.value || "Weighted Max";
    const weight = s => s.fields.find(f => f.name === "Weight"), sum = U.states.reduce((n, s) => n + (+weight(s)?.value || 0), 0), most = Math.max(2, ...U.states.map(s => 1.5 * (+weight(s)?.value || 0)));
    const opened = new Set([...view.querySelectorAll("details[open][data-p]")].map(d => d.dataset.p));

    // ready-made changes
    const tunes = L.tunes.filter(t => t.hero === hero), pick = el("select", { "aria-label": "Ready-made change", onchange: () => tell() }, tunes.map(t => el("option", { value: t.key }, t.title)));
    const says = el("span.note"), tell = () => says.textContent = tunes.find(t => t.key === pick.value).says, much = el("select", { "aria-label": "How much" }, el("option", { value: "" }, "A little"), el("option", { value: "1" }, "A lot"));
    const who = el("select", { "aria-label": "For whom" }, el("option", { value: "" }, "Only " + U.name), ...(hero ? [el("option", { value: "heroes" }, "All heroes")] : [el("option", { value: "enemies" }, "All enemies"), el("option", { value: "all" }, "All enemies and bosses")]));
    if (tunes.some(t => t.key === aiPick)) pick.value = aiPick;
    tell();
    const use = el("button.main", { onclick: guard(async () => {
      if (!await ensureMod()) return;
      aiPick = pick.value;
      const r = await call("aiTune", { Entry: aiNow, Name: pick.value, Set: who.value, On: !!much.value });
      await again(); toast(`Done, ${plural(r.n, "value")} in your mod. Press Apply to game to try it.`);
    }) }, "Use");

    const card = s => {
      const w = weight(s), [name, text] = AI_STATES[s.kind] || [s.kind, ""], v = +w?.value || 0, part = sum > 0 ? Math.round(100 * v / sum) : 0;
      const changed = s.fields.filter(f => f.was !== undefined).length;
      const slide = w && el("input", { type: "range", min: 0, max: most, step: .05, value: v, "aria-label": "How often: " + name, oninput: () => share.textContent = (+slide.value).toFixed(2), onchange: guard(async () => { if (await setValue(U.entry, w.path, String(+slide.value))) await again(); else slide.value = v; }) });
      const share = el("b", {}, v === 0 ? "never" : how === "Weighted Random" ? part + "%" : how === "Weighted Max" ? String(+v.toFixed(2)) : "used");
      const d = el("details", {}, el("summary", {}, "Distances, times and more", changed > 0 && el("i", {}, changed + " changed")), el("div.flds", {}, s.fields.map(f => field(f, U, redo))));
      d.dataset.p = s.path; d.open = opened.has(s.path) && same;
      return el("section.state" + (v === 0 ? ".off" : "") + (changed ? ".edited" : "") + (others && w?.mark ? ".foreign" : ""), {}, el("header", {}, el("div", {}, el("h3", {}, name), el("small", {}, text)), slide && el("span.slide", {}, slide, share)),
        ...[w?.was !== undefined && wasLine(w.was, guard(async () => { await setValue(U.entry, w.path, w.was); await again(); })), w && byLine(w.mark)].filter(Boolean), d);
    };
    view.dataset.of = aiNow;
    view.replaceChildren(el("header", {}, el("div", {}, el("h2", {}, U.name), el("small", {}, U.entry)), U.own && el("button.link", { onclick: guard(async () => { await call("aiReset", { Entry: U.entry }); await again(); }) }, "Undo changes made only here")),
      el("div.ready", {}, el("div.tools", {}, pick, much, who, use), says),
      el("h3", {}, "What it does, and how often"), el("p.note", {}, AI_CHOOSE[how] || ""), ...U.states.map(card),
      el("h3", {}, "In general"), el("div.flds", {}, U.general.map(v => field(v, U, redo))),
      el("p.note", {}, hero ? "This is how the hero acts while you play another one." : "Changes count for all of this kind that appear after the game is started again."));
    view.scrollTop = same ? top : 0;
  };
  if (!L.rows.some(r => r.entry === aiNow)) aiNow = (L.rows.find(r => r.group === "Enemies") || L.rows[0]).entry;
  fill();
  await load();
}
let aiPick = "";
