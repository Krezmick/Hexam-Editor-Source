"use strict";
/* The page with the animations: a list, and the character that plays them.
   The program sends where each joint is in every picture (30 to a second);
   here the body is bent to fit and drawn. */

const bytes64 = s => Uint8Array.from(atob(s || ""), c => c.charCodeAt(0));
const FPS = 30;

/* rows of 4, points in front: p' = p * m */
function mul4(a, ao, b, bo, out, o) {
  for (let i = 0; i < 4; i++) for (let j = 0; j < 4; j++)
    out[o + 4 * i + j] = a[ao + 4 * i] * b[bo + j] + a[ao + 4 * i + 1] * b[bo + 4 + j] + a[ao + 4 * i + 2] * b[bo + 8 + j] + a[ao + 4 * i + 3] * b[bo + 12 + j];
}

class Stage {
  constructor(canvas) {
    this.canvas = canvas;
    const gl = this.gl = canvas.getContext("webgl2", { antialias: true, alpha: true, premultipliedAlpha: true });
    if (!gl) throw new Error("no 3D");
    const prog = (v, f) => {
      const p = gl.createProgram();
      for (const [t, s] of [[gl.VERTEX_SHADER, v], [gl.FRAGMENT_SHADER, f]]) {
        const x = gl.createShader(t);
        gl.shaderSource(x, "#version 300 es\nprecision highp float;\n" + s); gl.compileShader(x); gl.attachShader(p, x);
      }
      gl.linkProgram(p);
      if (!gl.getProgramParameter(p, gl.LINK_STATUS)) throw new Error("no 3D: " + gl.getProgramInfoLog(p));
      return p;
    };
    this.solid = prog(
      "layout(location=0) in vec3 p; layout(location=1) in vec3 n; layout(location=2) in vec2 t; layout(location=3) in float g; uniform mat4 m; out vec3 N; out vec2 T; out float G; void main(){ N=n; T=t; G=g; gl_Position=m*vec4(p,1.); }",
      "in vec3 N; in vec2 T; in float G; uniform sampler2D tex; uniform float cut; uniform vec3 eye; out vec4 o; void main(){ vec4 c=texture(tex,T); if(c.a<cut) discard; vec3 n=normalize(N); float k=dot(n,normalize(eye+vec3(0.,.5,0.)));" +
      "float l=.62+.3*max(k,0.)+.2*max(n.y,0.)+.1*min(k,0.); o=vec4(mix(c.rgb*l*1.12,vec3(.1,.62,.66)*l*1.3,G*.55),1.); }");
    this.lines = prog("layout(location=0) in vec3 p; layout(location=1) in float a; uniform mat4 m; out float A; void main(){ A=a; gl_Position=m*vec4(p,1.); gl_PointSize=4.; }",
      "in float A; uniform vec4 col; out vec4 o; void main(){ o=vec4(col.rgb*col.a*A,col.a*A); }");
    this.where = (p, n) => gl.getUniformLocation(p, n);
    this.bufs = [0, 1, 2, 3, 4, 5].map(() => gl.createBuffer());
    this.white = this.texture([200, 196, 205, 255]);
    this.pics = {};
    this.yaw = .55; this.pitch = .12; this.zoom = 1; this.at = [0, 1, 0]; this.tall = 2;
    this.bones = false; this.time = 0;
  }
  texture(px) {
    const gl = this.gl, t = gl.createTexture();
    gl.bindTexture(gl.TEXTURE_2D, t);
    gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, 1, 1, 0, gl.RGBA, gl.UNSIGNED_BYTE, new Uint8Array(px));
    return t;
  }
  picture(name) {
    if (!name) return { t: this.white, cut: -1 };
    if (this.pics[name]) return this.pics[name];
    const gl = this.gl, r = this.pics[name] = { t: this.white, cut: -1 }, img = new Image();
    img.onload = () => {
      if (gl.isContextLost()) return;
      const t = gl.createTexture();
      gl.bindTexture(gl.TEXTURE_2D, t);
      gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, img);
      gl.generateMipmap(gl.TEXTURE_2D);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR);
      r.t = t; r.cut = holes(img) ? .5 : -1;
      this.dirty = true;
    };
    img.src = "/api/texture?name=" + encodeURIComponent(name);
    return r;
  }
  skeleton(joints) {
    this.joints = joints; this.used = this.links = null;
    this.local = new Float32Array(16); this.world = new Float32Array(16 * joints.length); this.bend = new Float32Array(16 * joints.length);
  }
  body(b) {
    this.b = null; this.dirty = true;
    if (!b) return;
    const f = s => new Float32Array(bytes64(s).buffer);
    const r = { n: b.corners, place: f(b.place), normal: f(b.normal), map: f(b.map), rest: f(b.rest), joint: new Uint16Array(bytes64(b.joint).buffer), weight: bytes64(b.weight), groups: b.groups };
    r.p = new Float32Array(3 * r.n); r.q = new Float32Array(3 * r.n);
    const gl = this.gl;
    gl.bindVertexArray(null);
    gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, this.bufs[3]); gl.bufferData(gl.ELEMENT_ARRAY_BUFFER, new Uint32Array(bytes64(b.faces).buffer), gl.STATIC_DRAW);
    gl.bindBuffer(gl.ARRAY_BUFFER, this.bufs[2]); gl.bufferData(gl.ARRAY_BUFFER, r.map, gl.STATIC_DRAW);
    this.b = r; this.glow = null;
    const use = new Set();
    r.weight.forEach((w, i) => { if (w > 40) use.add(r.joint[i]); });
    this.used = [...use]; this.links = null;
  }
  /* tint what hangs on some of the joints */
  mark(joints) {
    const b = this.b, gl = this.gl;
    this.glow = null; this.dirty = true;
    if (!b || !joints || !joints.length) return;
    const on = new Set(joints), v = new Float32Array(b.n);
    for (let i = 0; i < 4 * b.n; i++) if (b.weight[i] && on.has(b.joint[i])) v[i >> 2] += b.weight[i] / 255;
    gl.bindBuffer(gl.ARRAY_BUFFER, this.bufs[5]); gl.bufferData(gl.ARRAY_BUFFER, v, gl.STATIC_DRAW);
    this.glow = v;
  }
  motion(data) {
    this.data = data; this.count = data ? data.length / 10 / this.joints.length : 0; this.dirty = true;
  }
  /* where the joints are at a moment, between two pictures */
  pose(time) {
    const n = this.joints.length, d = this.data, x = Math.min(Math.max(time * FPS, 0), this.count - 1), a = Math.floor(x), b = Math.min(a + 1, this.count - 1), k = x - a, m = this.local, v = new Float32Array(10);
    for (let i = 0; i < n; i++) {
      const u = 10 * (a * n + i), w = 10 * (b * n + i);
      const s = d[u + 3] * d[w + 3] + d[u + 4] * d[w + 4] + d[u + 5] * d[w + 5] + d[u + 6] * d[w + 6] < 0 ? -1 : 1;
      for (let j = 0; j < 10; j++) v[j] = d[u + j] * (1 - k) + d[w + j] * k * (j > 2 && j < 7 ? s : 1);
      const l = Math.hypot(v[3], v[4], v[5], v[6]) || 1, X = v[3] / l, Y = v[4] / l, Z = v[5] / l, W = v[6] / l;
      m[0] = (1 - 2 * (Y * Y + Z * Z)) * v[7]; m[1] = 2 * (X * Y + W * Z) * v[7]; m[2] = 2 * (X * Z - W * Y) * v[7];
      m[4] = 2 * (X * Y - W * Z) * v[8]; m[5] = (1 - 2 * (X * X + Z * Z)) * v[8]; m[6] = 2 * (Y * Z + W * X) * v[8];
      m[8] = 2 * (X * Z + W * Y) * v[9]; m[9] = 2 * (Y * Z - W * X) * v[9]; m[10] = (1 - 2 * (X * X + Y * Y)) * v[9];
      m[12] = v[0]; m[13] = v[1]; m[14] = v[2]; m[15] = 1;
      const p = this.joints[i].parent;
      if (p < 0) this.world.set(m, 16 * i); else mul4(m, 0, this.world, 16 * p, this.world, 16 * i);
    }
    const B = this.b;
    if (!B) return;
    const M = this.bend, P = B.place, N = B.normal;
    for (let i = 0; i < n; i++) mul4(B.rest, 16 * i, this.world, 16 * i, M, 16 * i);
    for (let i = 0; i < B.n; i++) {
      const x = P[3 * i], y = P[3 * i + 1], z = P[3 * i + 2], a = N[3 * i], b = N[3 * i + 1], c = N[3 * i + 2];
      let px = 0, py = 0, pz = 0, nx = 0, ny = 0, nz = 0, all = 0;
      for (let j = 4 * i; j < 4 * i + 4; j++) {
        const w = B.weight[j], o = 16 * B.joint[j];
        if (!w) continue;
        all += w;
        px += w * (x * M[o] + y * M[o + 4] + z * M[o + 8] + M[o + 12]); py += w * (x * M[o + 1] + y * M[o + 5] + z * M[o + 9] + M[o + 13]); pz += w * (x * M[o + 2] + y * M[o + 6] + z * M[o + 10] + M[o + 14]);
        nx += w * (a * M[o] + b * M[o + 4] + c * M[o + 8]); ny += w * (a * M[o + 1] + b * M[o + 5] + c * M[o + 9]); nz += w * (a * M[o + 2] + b * M[o + 6] + c * M[o + 10]);
      }
      all = all || 1;
      B.p[3 * i] = px / all; B.p[3 * i + 1] = py / all; B.p[3 * i + 2] = pz / all;
      B.q[3 * i] = nx; B.q[3 * i + 1] = ny; B.q[3 * i + 2] = nz;
    }
  }
  /* the smallest box around what is shown: low x y z, high x y z */
  box() {
    const r = [1e9, 1e9, 1e9, -1e9, -1e9, -1e9], put = (a, o) => { for (let k = 0; k < 3; k++) { r[k] = Math.min(r[k], a[o + k]); r[k + 3] = Math.max(r[k + 3], a[o + k]); } };
    if (this.b) for (const g = this.b, i = { v: 0 }; i.v < g.n; i.v += 3) put(g.p, 3 * i.v);
    else this.shown().forEach(([i]) => put(this.world, 16 * i + 12));
    return r;
  }
  /* The joints that count, each with the next one that counts above it. A
     skeleton also has points that only hold something. Those that move the
     body are known once a body was shown; before that, those with others on
     them have to do. */
  shown() {
    if (this.links) return this.links;
    const J = this.joints, use = J.map(() => 0);
    if (this.used) this.used.forEach(i => use[i] = 1);
    else J.forEach((j, i) => { if (j.parent >= 0 && J[j.parent].parent >= 0) use[i] = use[j.parent] = 1; });
    const over = i => { do i = J[i].parent; while (i >= 0 && !use[i]); return i; };
    return this.links = J.flatMap((j, i) => use[i] ? [[i, over(i)]] : []);
  }
  frame() { // stand back far enough to see all of it, all the time
    this.pose(0);
    const b = this.box(), low = [b[1], b[4]];
    let t = Math.max((b[3] - b[0]) * .8, (b[5] - b[2]) * .8, .01);
    for (let i = 1; i < 9; i++) {
      this.pose((this.count - 1) / FPS * i / 9);
      const c = this.box();
      low[0] = Math.min(low[0], c[1]); low[1] = Math.max(low[1], c[4]);
      t = Math.max(t, (c[3] - c[0]) * .8, (c[5] - c[2]) * .8);
    }
    this.tall = Math.max(t, low[1] - low[0]); this.at = [(b[0] + b[3]) / 2, (low[0] + low[1]) / 2, (b[2] + b[5]) / 2];
  }
  follow() { // go along once the character is far from the middle
    const b = this.box(), lead = .2 * this.tall;
    for (const k of [0, 2]) {
      const c = (b[k] + b[k + 3]) / 2;
      this.at[k] = Math.min(Math.max(this.at[k], c - lead), c + lead);
    }
  }
  draw(time, ink) {
    const gl = this.gl, c = this.canvas, dpr = Math.min(devicePixelRatio || 1, 2), w = Math.max(1, Math.round(c.clientWidth * dpr)), h = Math.max(1, Math.round(c.clientHeight * dpr));
    if (c.width !== w || c.height !== h) { c.width = w; c.height = h; }
    gl.viewport(0, 0, w, h); gl.clearColor(0, 0, 0, 0); gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT);
    if (!this.data) return;
    this.pose(time); this.follow();
    const far = this.tall * 2.15 / this.zoom * Math.max(1, .75 * h / w), sy = Math.sin(this.yaw), cy = Math.cos(this.yaw), sp = Math.sin(this.pitch), cp = Math.cos(this.pitch);
    // The game counts x the other way round than WebGL, so x is mirrored.
    const back = [sy * cp, sp, cy * cp], side = [cy, 0, -sy], up = [-sy * sp, cp, -cy * sp], f = 1 / Math.tan(.33), n = far * .02, z = far * 30;
    const at = [-this.at[0], this.at[1], this.at[2]], eye = at.map((v, i) => v + back[i] * far), dot = (a, b) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
    const V = [side, up, back].map(r => [...r, -dot(r, eye)]), sx = f * h / w, A = -(z + n) / (z - n), B = -2 * z * n / (z - n);
    const m = new Float32Array(16);
    for (let k = 0; k < 4; k++) { const s = k === 0 ? -1 : 1; m[4 * k] = s * sx * V[0][k]; m[4 * k + 1] = s * f * V[1][k]; m[4 * k + 2] = s * (A * V[2][k]) + (k === 3 ? B : 0); m[4 * k + 3] = s * -V[2][k]; }
    gl.disable(gl.CULL_FACE); gl.enable(gl.DEPTH_TEST); gl.disable(gl.BLEND);
    const attr = (i, buf, size, data) => { gl.bindBuffer(gl.ARRAY_BUFFER, buf); if (data) gl.bufferData(gl.ARRAY_BUFFER, data, gl.DYNAMIC_DRAW); gl.enableVertexAttribArray(i); gl.vertexAttribPointer(i, size, gl.FLOAT, false, 0, 0); };
    if (this.b) {
      const b = this.b, p = this.solid;
      gl.useProgram(p); gl.uniformMatrix4fv(this.where(p, "m"), false, m); gl.uniform3f(this.where(p, "eye"), -back[0], back[1], back[2]); gl.uniform1i(this.where(p, "tex"), 0);
      attr(0, this.bufs[0], 3, b.p); attr(1, this.bufs[1], 3, b.q); attr(2, this.bufs[2], 2);
      if (this.glow) attr(3, this.bufs[5], 1); else { gl.disableVertexAttribArray(3); gl.vertexAttrib1f(3, 0); }
      gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, this.bufs[3]);
      for (const g of b.groups) {
        const t = this.picture(g.texture);
        gl.bindTexture(gl.TEXTURE_2D, t.t); gl.uniform1f(this.where(p, "cut"), t.cut);
        gl.drawElements(gl.TRIANGLES, g.count, gl.UNSIGNED_INT, 4 * g.from);
      }
      gl.disableVertexAttribArray(2); gl.disableVertexAttribArray(3);
    }
    const p = this.lines, line = (list, col, kind, alpha) => {
      const v = new Float32Array(list);
      attr(0, this.bufs[4], 4, v); gl.vertexAttribPointer(0, 3, gl.FLOAT, false, 16, 0); gl.enableVertexAttribArray(1); gl.vertexAttribPointer(1, 1, gl.FLOAT, false, 16, 12);
      gl.uniform4f(this.where(p, "col"), ...col, alpha); gl.drawArrays(kind, 0, v.length / 4);
    };
    gl.useProgram(p); gl.uniformMatrix4fv(this.where(p, "m"), false, m); gl.enable(gl.BLEND); gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA);
    // the floor, with lines that stay where they are while somebody walks
    const step = this.tall / 4, R = 9, grid = [], gx = Math.round(this.at[0] / step), gz = Math.round(this.at[2] / step), fade = (x, y) => Math.max(0, 1 - Math.hypot(x * step - this.at[0], y * step - this.at[2]) / (R * step));
    for (let i = -R; i <= R; i++) for (let j = -R; j < R; j++) for (const [a, b, c, d] of [[gx + i, gz + j, gx + i, gz + j + 1], [gx + j, gz + i, gx + j + 1, gz + i]]) grid.push(a * step, 0, b * step, fade(a, b), c * step, 0, d * step, fade(c, d));
    gl.depthMask(false); line(grid, ink, gl.LINES, .35); gl.depthMask(true);
    if (this.bones || !this.b) {
      gl.disable(gl.DEPTH_TEST);
      const l = [], W = this.world, o = i => [W[16 * i + 12], W[16 * i + 13], W[16 * i + 14], 1];
      const dots = [];
      for (const [i, q] of this.shown()) { dots.push(...o(i)); if (q >= 0) l.push(...o(q), ...o(i)); }
      line(l, this.b ? [.95, .72, .2] : ink, gl.LINES, 1); line(dots, this.b ? [.95, .72, .2] : ink, gl.POINTS, 1);
    }
    if (this.axes >= 0 && this.axes < this.joints.length) {
      gl.disable(gl.DEPTH_TEST);
      const W = this.world, i = 16 * this.axes, o = [W[i + 12], W[i + 13], W[i + 14]], long = this.tall * .11;
      [[.93, .3, .28], [.35, .8, .35], [.35, .55, 1]].forEach((col, k) => {
        const r = [W[i + 4 * k], W[i + 4 * k + 1], W[i + 4 * k + 2]], l = Math.hypot(...r) || 1, e = r.map((v, a) => o[a] + v / l * long), list = [];
        for (const [x, y] of [[0, 0], [.004, 0], [-.004, 0], [0, .004], [0, -.004]]) { const s = v => [v[0] + x * this.tall * .5, v[1] + y * this.tall * .5, v[2], 1]; list.push(...s(o), ...s(e)); }
        line(list, col, gl.LINES, 1);
      });
      line([...o, 1], [1, 1, 1], gl.POINTS, 1);
    }
    this.view = m;
    gl.disableVertexAttribArray(1);
  }
  /* the bone that is shown closest to a point of the picture, from 0 to 1 */
  near(x, y, of) {
    if (!this.view || !this.data) return -1;
    const W = this.world, m = this.view, c = this.canvas, far = c.clientWidth / c.clientHeight;
    let best = -1, d = .05;
    for (const i of of) {
      const p = [W[16 * i + 12], W[16 * i + 13], W[16 * i + 14]], q = k => p[0] * m[k] + p[1] * m[4 + k] + p[2] * m[8 + k] + m[12 + k], w = q(3);
      const e = Math.hypot((q(0) / w / 2 + .5 - x) * far, .5 - q(1) / w / 2 - y);
      if (w > 0 && e < d) { best = i; d = e; }
    }
    return best;
  }
  end() { this.gl.getExtension("WEBGL_lose_context")?.loseContext(); }
}

/* Whether a picture is cut out by its alpha, as hair is. Many keep something
   else there, how much they shine, which has all the shades between. */
function holes(img) {
  const c = document.createElement("canvas"); c.width = c.height = 64;
  const x = c.getContext("2d", { willReadFrequently: true }); x.imageSmoothingEnabled = false; x.drawImage(img, 0, 0, 64, 64);
  const d = x.getImageData(0, 0, 64, 64).data; let low = 0, high = 0;
  for (let i = 3; i < d.length; i += 4) { if (d[i] < 24) low++; else if (d[i] > 230) high++; }
  return low > 200 && high > 800 && low + high > 3600;
}

/* Bones have the names their makers gave them. */
function boneText(joints, i) {
  const n = joints[i]?.name || "";
  if (!n || n.startsWith("#")) return "Bone " + i;
  const s = n.replace(/_?bound(?=_)/i, "").replace(/([a-z])([A-Z])/g, "$1 $2").replace(/_+/g, " ").trim();
  return s ? s[0].toUpperCase() + s.slice(1) : n;
}

/* what a row of keys says at a moment, as the game gets it */
function keyValue(keys, t) {
  if (!keys.length) return null;
  if (t <= keys[0].at || keys.length === 1) return keys[0].v;
  for (let i = 1; i < keys.length; i++) if (t < keys[i].at) {
    let u = (t - keys[i - 1].at) / (keys[i].at - keys[i - 1].at); u = u * u * (3 - 2 * u);
    return keys[i].v.map((v, k) => keys[i - 1].v[k] + (v - keys[i - 1].v[k]) * u);
  }
  return keys[keys.length - 1].v;
}

/* "CL004F029_Buki_Attack_Light01" is easier to read as "Attack Light01" */
function animName(name, who) {
  let s = name.replace(/^cl?\d+[a-z]?\d*[_ ]/i, "").replace(/\.clm$/i, "");
  if (who) s = s.replace(new RegExp("^" + who.replace(/[^\w]/g, "\\$&") + "[_ ]", "i"), "");
  s = s.replace(/_/g, " ").trim();
  return s ? s[0].toUpperCase() + s.slice(1) : name;
}
const eventWords = { footStep: "Footstep", attackHit: "Hit lands", attackAllowButtonRead: "Next button counts", attackPause: "Pause", ArmDisarm: "Draws or puts away the weapon", useItem: "Uses the item", openDoor: "Door opens" };
const eventText = e => /playSound(NP)?$/.test(e.name) ? "Sound: " + (e.text || "?") : (eventWords[e.name] || e.name) + (e.text ? ": " + e.text : "");
const secs = t => t.toFixed(2) + " s";

let animWho = ""; // the character that was looked at last
async function animTab(body) {
  body.replaceChildren(el("p.note", {}, "Looking through the game for animations. This takes a moment the first time."));
  const { sets } = await call("animSets");
  if (tab !== "anim") return;
  if (!sets.length) { body.replaceChildren(el("p.note", {}, "No animations were found in the game's archive.")); return; }
  if (!sets.some(s => s.name === animWho)) animWho = (sets.find(s => /^buki$/i.test(s.title)) || sets.find(s => s.body) || sets[0]).name;
  const opts = l => l.map(s => el("option", { value: s.name }, `${s.title[0].toUpperCase() + s.title.slice(1)} (${s.count})${s.mine ? ", changed" : ""}`)), rest = sets.filter(s => !s.body);
  const who = el("select", { "aria-label": "Character", onchange: guard(async () => { animWho = who.value; q = ""; find.value = ""; await load(); }) }, el("optgroup", { label: "With a model" }, opts(sets.filter(s => s.body))), rest.length > 0 && el("optgroup", { label: "Without a model" }, opts(rest)));
  who.value = animWho;
  const list = el("div.list.scroll"), note = el("span.note"), view = el("div.stageBox"), split = el("div.split.stageSplit", {}, list, view);
  const find = searchBox(() => fill(), "Search animations, such as walk");
  body.replaceChildren(el("div.tools", {}, who, find, note), split);

  let A, stage, open = -1, time = 0, playing = true, loop = true, speed = 1, uses = {}, last = 0, turn = 0;
  const canvas = el("canvas", { tabIndex: 0, "aria-label": "The character. Drag to turn it, use the wheel to come closer." });
  const title = el("h2"), sub = el("small"), clock = el("span.clock"), marks = el("div.marks"), events = el("div.events"), when = el("div"), warn = el("p.note"), work = el("div"), moments = el("div.marks.keys");
  const bar = el("input", { type: "range", min: 0, max: 1, step: "any", value: 0, "aria-label": "Moment", oninput: () => { time = +bar.value; play(false); if (stage) stage.dirty = true; tell(); } });
  const button = el("button.main", { onclick: () => { if (!playing && !loop && time >= length() - .001) time = 0; play(!playing); } }, "Pause");
  const step = d => el("button.plain", { title: d < 0 ? "One picture back" : "One picture on", "aria-label": d < 0 ? "One picture back" : "One picture on", onclick: () => { play(false); time = Math.min(Math.max((Math.round(time * FPS) + d) / FPS, 0), length()); stage && (stage.dirty = true); tell(); } }, d < 0 ? "\u2039" : "\u203a");
  const pace = el("select", { "aria-label": "Speed", onchange: () => speed = +pace.value }, [.1, .25, .5, 1, 2].map(v => el("option", { value: v }, v === 1 ? "Normal speed" : v + " x speed"))); pace.value = 1;
  const again = el("input", { type: "checkbox", checked: true, onchange: () => loop = again.checked }), bones = el("input", { type: "checkbox", onchange: () => { if (stage) { stage.bones = bones.checked; stage.dirty = true; } } });
  const wear = el("select", { "aria-label": "Model", onchange: guard(() => dress()) });
  const length = () => open < 0 ? 0 : A.motions[open].len / FPS;
  const play = on => { playing = on; button.textContent = on ? "Pause" : "Play"; };
  const tell = () => { E.tick(); bar.value = time; clock.textContent = `${secs(time)} of ${secs(length())}`; };
  view.replaceChildren(el("header", {}, el("div", {}, title, sub), wear), el("div.stage.short", {}, canvas, warn), el("div.line", {}, bar, marks, moments),
    el("div.tools", {}, button, step(-1), step(1), clock, pace, el("label", {}, again, " Repeat"), el("label", {}, bones, " Skeleton")), work, when, events);

  let ink = [.5, .5, .5];
  const ground = () => { const m = getComputedStyle(view).color.match(/[\d.]+/g); if (m) ink = m.slice(0, 3).map(v => v / 255); };
  try { stage = new Stage(canvas); } catch (e) {
    canvas.hidden = true; warn.textContent = "The character cannot be shown because 3D graphics are switched off in the browser that shows this window. The list still works.";
  }
  const tick = now => {
    if (tab !== "anim" || !canvas.isConnected) { stage?.end(); return; }
    requestAnimationFrame(tick);
    const dt = Math.min((now - last) / 1000, .1); last = now;
    if (!stage || open < 0 || document.hidden) return;
    const size = canvas.clientWidth + "x" + canvas.clientHeight;
    if (playing) {
      const l = length();
      time += dt * speed;
      if (time > l) { if (loop && l > 0) { time %= l; if (stage.home) stage.at = [...stage.home]; } else { time = l; play(false); } }
      tell();
    } else if (!stage.dirty && stage.size === size) return;
    stage.dirty = false; stage.size = size;
    ground(); stage.draw(time, ink);
  };
  const dress = async () => {
    if (!stage) return;
    const n = ++turn, b = wear.value ? await call("animBody", { Name: wear.value }) : null;
    if (n !== turn || tab !== "anim") return;
    stage.body(b && b.joints === A.joints.length ? b : null);
    E.dressed();
    if (stage.data) { const z = stage.zoom; stage.frame(); stage.zoom = z; stage.home = [...stage.at]; }
  };
  let asked = 0;
  const moves = async (i, attempt) => {
    const r = await fetch(`/api/animation?name=${encodeURIComponent(animWho)}&n=${i}${attempt ? "&try=" + encodeURIComponent(JSON.stringify(attempt)) : ""}`);
    if (!r.ok) throw new Error((await r.json()).error || "This animation could not be read");
    return new Float32Array(await r.arrayBuffer());
  };
  const E = animEdit({
    work, moments, get A() { return A; }, get stage() { return stage; }, get open() { return open; }, body: () => wear.value,
    get picture() { return Math.round(Math.min(time, length()) * FPS); },
    go(at) { play(false); time = Math.min(Math.max(at / FPS, 0), length()); if (stage) stage.dirty = true; tell(); E.tick(); },
    hold() { play(false); },
    async again(attempt) { // the same moment with other bones
      if (!stage || open < 0) return;
      const i = open, d = await moves(i, attempt);
      if (tab !== "anim" || i !== open) return;
      stage.motion(d);
    },
    rows: () => { fill(); mark(); },
  });
  const show = async i => {
    open = i; mark();
    const m = A.motions[i], n = ++asked;
    title.textContent = animName(m.name, A.title); sub.textContent = m.name;
    E.show();
    time = 0; bar.max = m.len / FPS || 1; tell();
    const ev = m.events || [], pick = e => () => { play(false); time = Math.min(Math.max(e.at / FPS, 0), length()); if (stage) stage.dirty = true; tell(); };
    marks.replaceChildren(...ev.map(e => el("button" + (/playSound/.test(e.name) ? ".snd" : e.name === "footStep" ? ".foot" : ""), { style: `left:${100 * Math.min(Math.max(e.at / (m.len || 1), 0), 1)}%`, title: `${secs(e.at / FPS)}  ${eventText(e)}`, tabIndex: -1, onclick: pick(e) })));
    events.replaceChildren(...(ev.length ? [el("h3", {}, "What happens when"), ...ev.map(e => el("button.link", { onclick: pick(e) }, el("span", {}, secs(e.at / FPS)), eventText(e)))] : []));
    tellUses();
    if (!stage) return;
    const d = await moves(i);
    if (n !== asked || tab !== "anim") return;
    const z = stage.zoom;
    stage.motion(d); stage.frame(); stage.zoom = z; stage.home = [...stage.at]; time = 0;
  };
  const tellUses = () => {
    const u = open < 0 ? null : uses[A.motions[open].name];
    when.replaceChildren(...(u ? [el("h3", {}, "When the game plays it"), el("p", {}, [...new Set(u.map(x => nice(x.state)))].join(", ")),
      el("p.note", {}, "Set in ", [...new Set(u.map(x => x.file))].flatMap((f, k) => [k > 0 && ", ", el("button.link", { onclick: () => { tab = "files"; q = f; dataPage(); } }, f)]), ". Speed, blending and which animation is used can be changed there.")] : []));
  };
  const nice = s => { s = s.replace(/_/g, " ").toLowerCase(); return s && s[0].toUpperCase() + s.slice(1); };
  const mark = () => list.querySelectorAll("[data-n]").forEach(b => +b.dataset.n === open ? b.setAttribute("aria-current", "true") : b.removeAttribute("aria-current"));
  const fill = () => {
    const f = q.trim().toLowerCase().split(/[\s_]+/).filter(Boolean);
    const rows = A.motions.map((m, i) => ({ m, i, t: animName(m.name, A.title) })).filter(r => f.every(w => (r.m.name + " " + r.t + " " + (uses[r.m.name] || []).map(u => u.state).join(" ") + " " + (r.m.events || []).map(e => e.text || "").join(" ")).toLowerCase().includes(w)));
    note.textContent = f.length ? `${rows.length} of ${A.motions.length} animations` : A.motions.length === 1 ? "1 animation" : `${A.motions.length} animations`;
    list.replaceChildren(...rows.map(r => { const b = el("button.file" + (E.has(r.i) ? ".mine" : ""), { title: r.m.name, onclick: guard(async () => { play(true); await show(r.i); }) }, el("span", {}, r.t), E.has(r.i) && el("span.dot", {}, "changed"), el("span.note", {}, (r.m.len / FPS).toFixed(1) + " s")); b.dataset.n = r.i; return b; }));
    if (!rows.length) list.replaceChildren(el("p.note", { style: "padding:20px" }, "No animation of this character matches."));
    mark();
  };
  const load = async () => {
    open = -1; uses = {};
    const name = animWho, r = await call("animList", { Name: name });
    if (tab !== "anim" || name !== animWho) return;
    A = r; stage?.skeleton(A.joints); stage?.motion(null); stage?.body(null);
    wear.replaceChildren(...A.bodies.map(b => el("option", { value: b.name }, b.title)), el("option", { value: "" }, "Skeleton only"));
    wear.value = A.bodies.length ? A.bodies[0].name : "";
    E.load();
    fill(); list.scrollTop = 0;
    const idle = A.motions.findIndex(m => m.len > 5 && /idle/i.test(m.name)), some = A.motions.findIndex(m => m.len > 5);
    if (A.motions.length) await Promise.all([show(Math.max(idle >= 0 ? idle : some, 0)), dress()]);
    const u = (await call("animUses", { Name: name })).uses;
    if (tab !== "anim" || name !== animWho) return;
    uses = u; tellUses(); if (q) fill();
  };
  let drag = null, press = null;
  canvas.onpointerdown = e => { drag = press = [e.clientX, e.clientY]; canvas.setPointerCapture(e.pointerId); };
  canvas.onpointermove = e => { if (!drag || !stage) return; stage.yaw -= (e.clientX - drag[0]) * .01; stage.pitch = Math.min(Math.max(stage.pitch + (e.clientY - drag[1]) * .008, -.6), 1.5); drag = [e.clientX, e.clientY]; stage.dirty = true; };
  canvas.onpointercancel = () => drag = null;
  canvas.onpointerup = e => {
    drag = null;
    if (!press || !stage || Math.hypot(e.clientX - press[0], e.clientY - press[1]) > 3) return;
    const r = canvas.getBoundingClientRect(), i = stage.near((e.clientX - r.left) / r.width, (e.clientY - r.top) / r.height, E.bones());
    if (i >= 0) E.pick(i);
  };
  canvas.addEventListener("wheel", e => { e.preventDefault(); if (stage) { stage.zoom = Math.min(Math.max(stage.zoom * Math.exp(-e.deltaY * .0012), .3), 8); stage.dirty = true; } }, { passive: false });
  canvas.ondblclick = () => { if (stage) { stage.yaw = .55; stage.pitch = .12; stage.zoom = 1; stage.dirty = true; } };
  canvas.onkeydown = e => {
    const k = { ArrowLeft: ["yaw", .15], ArrowRight: ["yaw", -.15], ArrowUp: ["pitch", .1], ArrowDown: ["pitch", -.1] }[e.key];
    if (e.key === " ") button.click(); else if (k && stage) { stage[k[0]] += k[1]; stage.pitch = Math.min(Math.max(stage.pitch, -.6), 1.5); stage.dirty = true; } else return;
    e.preventDefault();
  };
  requestAnimationFrame(t => { last = t; tick(t); });
  await load();
}

/* What can be changed: the bones of one animation, all the time or at moments,
   or of all animations together, which gives somebody other proportions. */
function animEdit(P) {
  let lines = [], bone = -1, tool = "turn", all = false, glowing = 0, trying = 0, waiting = null, bones = [];
  const TOOLS = { turn: { label: "Turn", from: -120, to: 120, step: 1, none: 0, unit: "degrees", n: 3 }, move: { label: "Move", from: -.5, to: .5, step: .005, none: 0, unit: "metres", n: 3 },
    size: { label: "Size", from: .2, to: 3, step: .01, none: 1, unit: "times", n: 1 }, length: { label: "Distance", from: .2, to: 3, step: .01, none: 1, unit: "times", n: 1 } };
  const HELP = { turn: "Around the red, green and blue line in the picture.", move: "Away from its place. The lines in the picture belong to the bone, these directions to the bone it hangs on.",
    size: "Of the bone and of all that hangs on it.", length: "To the bone it hangs on: the distance for a shin makes the thigh longer." };
  const who = el("select", { "aria-label": "Bone", onchange: () => pick(+who.value) });
  const which = el("select", { "aria-label": "What to change", onchange: () => { tool = which.value; tick(true); } }, Object.entries(TOOLS).map(([k, t]) => el("option", { value: k }, t.label)));
  const scope = el("select", { "aria-label": "Where", onchange: () => { all = scope.value === "all"; tick(true); } }, el("option", { value: "one" }, "In this animation"), el("option", { value: "all" }, "In all animations of this character"));
  const when = el("select", { "aria-label": "When", onchange: guard(() => switchWhen()) }, el("option", { value: "always" }, "All the time"), el("option", { value: "key" }, "At this moment"));
  const names = ["Red", "Green", "Blue"], sides = ["Side", "Up", "Forward"];
  const slides = [0, 1, 2].map(k => {
    const r = el("input", { type: "range", oninput: () => { no.value = +(+r.value).toFixed(3); attempt(); }, onchange: guard(() => keep()) });
    const no = el("input.short", { inputMode: "decimal", onchange: guard(() => { r.value = no.value; return keep(); }) }), word = el("span.axis");
    return { r, no, word, row: el("span.slide", {}, word, r, no) };
  });
  const help = el("p.note"), changes = el("div.lines"), told = el("div");
  const whole = el("input", { type: "range", min: .3, max: 2, step: .01, "aria-label": "Size of the whole character", oninput: () => { wholeNo.value = (+whole.value).toFixed(2); preview({ whole: String(+whole.value) }); }, onchange: guard(() => save({ whole: +whole.value === 1 ? "" : String(+whole.value) })) });
  const wholeNo = el("input.short", { inputMode: "decimal", "aria-label": "Size of the whole character as a number", onchange: guard(() => { const v = parseFloat(wholeNo.value.replace(",", ".")); return save({ whole: v === 1 ? "" : String(v) }); }) });
  const file = el("input", { type: "file", accept: ".glb,model/gltf-binary", hidden: true, onchange: guard(async () => {
    const f = file.files[0]; file.value = "";
    if (!f || !await ensureMod()) return;
    P.hold();
    const r = await call(`putMotion?name=${encodeURIComponent(animWho)}&n=${P.open}&body=${encodeURIComponent(P.body())}`, null, f);
    lines = r.lines; await after();
    told.replaceChildren(el("div.report", {}, el("h3", {}, "The animation is in your mod"), r.notes.map(n => el("p", {}, n[0].toUpperCase() + n.slice(1) + "."))));
  }) });
  const out = el("a.btn", { download: "" }, "Save for Blender");
  const undoOne = el("button.link", { onclick: guard(async () => { lines = (await call("dropMotion", { Name: animWho, N: P.open })).lines; told.replaceChildren(); await after(); }) }, "This animation back to the original");
  const by = el("p.by");
  P.work.replaceChildren(by, el("h3", {}, "Change it"),
    el("div.parts", {}, el("span", {}, "Whole character"), el("span.slide", {}, whole, wholeNo, el("span.note", {}, "times the size")),
      el("span", {}, "Bone"), el("div.trio", {}, who, which), el("span", {}, "Where"), el("div.trio", {}, scope, when), el("span"), el("div.slides", {}, slides.map(s => s.row), help)),
    changes, el("div.tools", {}, out, el("button.plain", { onclick: () => file.click() }, "Bring in a changed animation"), undoOne, file), told,
    el("details.how", {}, el("summary", {}, "How to change an animation in Blender"), el("ol", {}, ["In Blender (free, blender.org) set the frame rate to 30 first: Output, Format, Frame Rate. Do this before you import, or every movement gets new keys.",
      "Press Save for Blender here, then in Blender choose File, Import, glTF 2.0. Select the skeleton and switch to Pose Mode.",
      "Move the bones and set keys. The animation may become longer or shorter. Keep the names of the bones and of the animation.",
      "Choose File, Export, glTF 2.0 with the format glTF Binary (.glb), and leave Animation ticked.",
      "Press Bring in a changed animation and choose that file. Only the bones that move in another way go into your mod."].map(t => el("li", {}, t))),
      el("p.note", {}, "A new animation takes the place of one the game has, and is played when that one was. Steps, sounds and hits keep their place in it: in the middle they stay in the middle.")));

  const unique = i => { const n = P.A.joints[i].name; return n.startsWith("#") || /[\s,@=#>"]|^\d/.test(n) || P.A.joints.some((j, k) => k !== i && j.name.toLowerCase() === n.toLowerCase()) ? String(i) : n; };
  const mine = () => lines.filter(l => l.what === tool && l.bones?.length === 1 && l.bones[0] === bone && l.motion === (all ? -1 : P.open));
  const keys = () => mine().filter(l => l.at >= 0).map(l => ({ at: l.at, path: l.path, v: l.value.split(/\s+/).map(Number) })).sort((a, b) => a.at - b.at);
  const still = () => { const l = mine().find(l => l.at < 0); return l && { path: l.path, v: l.value.split(/\s+/).map(Number) }; };
  const start = () => (all ? "" : P.A.refs[P.open] + " > ") + tool + " " + unique(bone);
  const text = v => v.map(x => +(+x).toFixed(4)).join(" ");
  const read = () => { const t = TOOLS[tool], v = slides.map(s => { const x = parseFloat(s.no.value.replace(",", ".")); return isFinite(x) ? x : t.none; }); return t.n === 1 ? [v[0], v[0], v[0]] : v; };
  const none = () => Array(3).fill(TOOLS[tool].none);

  /* the lines that make what the sliders say come true */
  const wanted = () => {
    const v = read(), set = {}, k = keys(), s = still(), base = start(), plain = v.every(x => x === TOOLS[tool].none);
    if (all || when.value === "always") {
      k.forEach(x => set[x.path] = "");
      set[s ? s.path : base] = plain ? "" : text(v);
      return set;
    }
    const at = P.picture, len = Math.floor(P.A.motions[P.open].len);
    if (s) set[s.path] = "";
    const same = k.find(x => Math.abs(x.at - at) < .5);
    set[same ? same.path : `${base} @ ${at}`] = text(v);
    if (!k.length) for (const n of [Math.max(0, at - 8), Math.min(len, at + 8)]) if (n !== at) set[`${base} @ ${n}`] = text(s ? s.v : none());
    return set;
  };
  const preview = set => { // one question at a time, and the last one counts
    P.hold();
    waiting = set;
    if (trying) return;
    trying = 1;
    (async () => { while (waiting) { const w = waiting; waiting = null; try { await P.again(w); } catch (e) { toast(e.message, true); waiting = null; } } trying = 0; })();
  };
  const attempt = () => { if (bone >= 0 && P.open >= 0) preview(wanted()); };
  const keep = () => save(wanted());
  const after = async () => { waiting = null; await refresh(); P.A.lines = lines; await P.again(); P.rows(); tick(true); list(); };
  const save = async set => {
    if (!await ensureMod()) { await P.again(); return tick(true); }
    try { lines = (await call("animLines", { Name: animWho, Values: set })).lines; } catch (e) { await P.again(); tick(true); throw e; }
    await after();
  };
  const switchWhen = async () => {
    const k = keys();
    if (when.value === "always" && k.length) { const v = keyValue(k, P.picture), set = Object.fromEntries(k.map(x => [x.path, ""])); set[start()] = v.every(x => x === TOOLS[tool].none) ? "" : text(v); await save(set); }
    else tick();
  };
  let drawn = "";
  /* the sliders say what is true at the moment that is shown */
  const tick = fresh => {
    if (!P.A || P.open < 0 || bone < 0) return;
    const t = TOOLS[tool], k = all ? [] : keys(), s = still(), id = [bone, tool, all, P.open, k.length].join();
    if (fresh || id !== drawn) {
      drawn = id;
      when.hidden = all;
      if (k.length) when.value = "key"; else if (s) when.value = "always";
      slides.forEach((x, i) => {
        x.row.hidden = i >= t.n; x.r.min = t.from; x.r.max = t.to; x.r.step = t.step;
        x.word.textContent = t.n === 1 ? "" : (tool === "turn" ? names : sides)[i]; x.word.hidden = t.n === 1; x.word.className = "axis" + (tool === "turn" ? " c" + i : "");
        x.r.setAttribute("aria-label", t.n === 1 ? t.label : `${t.label}, ${x.word.textContent}`); x.no.setAttribute("aria-label", x.r.getAttribute("aria-label") + ", in " + t.unit);
      });
      help.textContent = HELP[tool] + (!all && when.value === "key" ? (k.length ? " It goes gently from one mark on the time line to the next. A change here sets a mark at the moment that is shown." : " Move the time line to the moment first. The change comes and goes gently around it.") : "");
      P.moments.replaceChildren(...k.map(x => el("button", { style: `left:${100 * Math.min(x.at / (P.A.motions[P.open].len || 1), 1)}%`, title: `${secs(x.at / FPS)}  ${t.label} ${text(x.v)}`, "aria-label": `Mark at ${secs(x.at / FPS)}`, onclick: () => P.go(x.at) })));
    }
    if (slides.some(x => x.r === document.activeElement || x.no === document.activeElement) && !fresh) return;
    const v = k.length ? keyValue(k, P.picture) : s ? s.v : none();
    slides.forEach((x, i) => { x.r.value = v[i]; x.no.value = +(+v[i]).toFixed(3); });
  };
  const tellGroup = g => {
    const l = g[0], t = TOOLS[l.what], v = l.value.split(/\s+/);
    if (l.what === "whole") return `The whole character: ${v[0]} times the size`;
    if (l.what === "from") return "Has a movement of its own, " + l.value.split("/").pop();
    const w = l.bones.map(i => boneText(P.A.joints, i)).join(", ");
    if (g.length > 1) return `${w}: ${t.label.toLowerCase()} with ${g.length} marks`;
    const at = l.at >= 0 ? ` at ${secs(l.at / FPS)}` : "";
    return { turn: `${w}: turned by ${v.join(", ")} degrees`, move: `${w}: moved by ${v.join(", ")} metres`, size: `${w}: ${v[0] === v[1] && v[1] === v[2] ? v[0] : v.join(" by ")} times the size`, length: `${w}: ${v[0]} times as far away` }[l.what] + at;
  };
  const list = () => {
    const w = lines.find(l => l.what === "whole");
    whole.value = w ? w.value.split(/\s+/)[0] : 1; wholeNo.value = w ? w.value.split(/\s+/)[0] : "1";
    const groups = new Map();
    for (const l of lines) if (l.motion < 0 || l.motion === P.open) { const k = l.at >= 0 ? [l.motion, l.what, l.bones].join("|") : l.path; groups.set(k, [...(groups.get(k) || []), l]); }
    const row = g => el("p.changeline", {}, g[0].bones?.length === 1 ? el("button.link", { onclick: () => { all = g[0].motion < 0; scope.value = all ? "all" : "one"; tool = which.value = g[0].what; pick(g[0].bones[0]); if (g[0].at >= 0) P.go(g[Math.floor(g.length / 2)].at); } }, tellGroup(g)) : tellGroup(g), " ",
      el("button.link", { onclick: guard(() => save(Object.fromEntries(g.map(l => [l.path, ""])))) }, "Undo"));
    const G = [...groups.values()], here = G.filter(g => g[0].motion >= 0), every = G.filter(g => g[0].motion < 0);
    changes.replaceChildren(...(every.length ? [el("h3", {}, "Changed in all animations"), ...every.map(row)] : []), ...(here.length ? [el("h3", {}, "Changed in this one"), ...here.map(row)] : []));
    undoOne.hidden = !here.length;
    out.href = `/api/motion?name=${encodeURIComponent(animWho)}&n=${P.open}&body=${encodeURIComponent(P.body())}`;
  };
  const pick = i => {
    bone = i; who.value = i;
    if (![...who.options].some(o => +o.value === i)) who.append(el("option", { value: i }, boneText(P.A.joints, i))), who.value = i;
    const S = P.stage;
    if (S) {
      const under = j => { for (let k = j; k >= 0; k = P.A.joints[k].parent) if (k === i) return true; return false; };
      S.axes = i; S.dirty = true; S.mark(P.A.joints.map((_, j) => j).filter(under));
      clearTimeout(glowing); glowing = setTimeout(() => { S.mark(null); }, 900);
    }
    tick(true);
  };
  return {
    has: i => lines.some(l => l.motion === i), pick, tick, bones: () => bones,
    load() {
      lines = P.A.lines || []; bone = -1; told.replaceChildren(); drawn = "";
      by.textContent = has(P.A.others) ? "Also changed by " + P.A.others.join(", ") : ""; by.hidden = !has(P.A.others);
      P.work.hidden = P.A.motions.length === 0;
    },
    dressed() { // the bones that move something are known now
      const S = P.stage, J = P.A.joints, used = new Set(S?.used || []);
      bones = used.size ? J.map((_, i) => i).filter(i => used.has(i)) : J.map((_, i) => i).filter(i => !J[i].name.startsWith("#"));
      if (!bones.length) bones = J.map((_, i) => i);
      const hands = J.map((_, i) => i).filter(i => !bones.includes(i) && /weapon|^root$/i.test(J[i].name));
      who.replaceChildren(el("optgroup", { label: "Bones of the body" }, bones.map(i => el("option", { value: i }, boneText(J, i)))), ...(hands.length ? [el("optgroup", { label: "Others" }, hands.map(i => el("option", { value: i }, boneText(J, i))))] : []));
      const f = bone >= 0 ? bone : bones.find(i => /^(neck|head|skull)/i.test(J[i].name)) ?? bones[0];
      pick(f); list();
    },
    show() { told.replaceChildren(); drawn = ""; list(); tick(true); },
  };
}
