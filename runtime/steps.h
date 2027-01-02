/* Footprints in the snow. The game keeps a skeleton for each hero and can tell
   where a bone of it is. A foot that stands still on the ground for a moment
   leaves a print, where the game says that the ground is snow, or where one of
   its pictures of snow lies. Each print is a box that is laid over the ground,
   and the shader of the mod is asked for every point of the scene inside of it. */
#define PRINTS 340
typedef struct { float at[3], n[3], u[3], v[3], size, seed, age, left, foot; int kind, going; } Print;
static Print prints[PRINTS];
static u32 printsN;
typedef struct { float ref[3], t, last[3], way[3]; int down, any; } Foot;
typedef struct { char *who; void *bones; int a[2], b[2], kind, told; float low, was[3], walked; u32 side; Foot foot[2]; char name[16]; } Walker;
static Walker walkers[4];
static const void *jointWay;          /* the game's own function for where a bone is */

static int ours(const void *p)        /* inside of the game program? */
{
	const unsigned char *b = (const unsigned char *)exe;
	u32 all = *(const u32 *)(b + *(const u32 *)(b + 0x3c) + 0x50);
	return (const unsigned char *)p > b && (const unsigned char *)p < b + all;
}

/* looks for that function: it gets the model in eax, the number of the bone and where to put the matrix */
static void findJoints(void)
{
	static const unsigned char is[] = { 0x55, 0x8b, 0xec, 0x83, 0xe4, 0xf0, 0x83, 0xec, 0x48, 0x56, 0x57, 0x8b, 0xf0, 0xe8 }, then[] = { 0x83, 0x7e, 0x14, 0x00, 0x74, 0x12, 0x8b, 0x4e, 0x14, 0x8b, 0x01, 0x8b, 0x55, 0x08, 0x8b, 0x40, 0x20, 0x52, 0xff, 0xd0 };
	static int tried;
	const unsigned char *b = (const unsigned char *)exe, *h = b + *(const u32 *)(b + 0x3c), *p;
	u32 all = *(const u32 *)(h + 0x50), i, k, n = *(const u32 *)(h + 0x1c), from = *(const u32 *)(h + 0x2c);
	if (tried || from > all || n > all - from || n < 64)
		return;
	tried = 1;
	for (p = b + from, i = 0; i < n - 64; i++, p++) {
		if (*p != 0x55)
			continue;
		for (k = 1; k < sizeof is && p[k] == is[k]; k++)
			;
		if (k < sizeof is)
			continue;
		for (k = 0; k < sizeof then && p[sizeof is + 4 + k] == then[k]; k++)
			;
		if (k == sizeof then) {
			jointWay = p;
			return;
		}
	}
	say("footprints: the bones of the heroes are not known in this game program, their steps are guessed");
}

static int jointPlace(void *model, int joint, float *to)
{
	float m[17];
	void *a = model, *c, *d;
	int i;
	if (!jointWay || joint < 0)
		return 0;
	__asm__ volatile("pushl %3\n\tpushl %4\n\tcall *%5" : "+a"(a), "=&c"(c), "=&d"(d) : "S"(m), "D"(joint), "b"(jointWay)
			 : "memory", "cc", "st", "st(1)", "st(2)", "st(3)", "st(4)", "st(5)", "st(6)", "st(7)");
	for (i = 0; i < 3; i++)
		if (!(m[12 + i] > -1e6f && m[12 + i] < 1e6f))
			return 0;
	memcpy(to, m + 12, 12);
	return 1;
}

static int jointNamed(void *bones, const char *name)
{
	typedef int (__attribute__((thiscall)) *Find)(void *, u32);
	void **v = NULL, *f = NULL;
	u32 h = 0;
	if (!peek(bones, &v, 4) || !ours(v) || !peek(v + 10, &f, 4) || !ours(f))
		return -1;
	for (; *name; name++)
		h = h * 33 ^ (u32)(*name >= 'A' && *name <= 'Z' ? *name + 32 : *name);
	return ((Find)f)(bones, h);
}

/* Every hero was made with other names for the same bones. The first ones are
   those that carry the body, the last only help the one who animates. */
static void whoIs(Walker *w, char *who, void *bones)
{
	static const char *const ankle[] = { "%s_bound_ankle", "%s_ankle", "%s_ik_ankle", "%s_ctrl_ankle" };
	static const char *const ball[] = { "%s_bound_ball", "%s_ball", "%s_ik_ball", "%s_ctrl_ball", "%s_toe", "%s_heel" };
	static const char *const side[] = { "left", "right" };
	char name[48], *p = NULL;
	u32 i, s;
	memset(w, 0, sizeof *w);
	w->who = who;
	w->bones = bones;
	w->low = 0.22f;
	for (s = 0; s < 2; s++) {
		w->a[s] = w->b[s] = -1;
		for (i = 0; i < 4 && w->a[s] < 0 && bones; i++) {
			wsprintfA(name, ankle[i], side[s]);
			w->a[s] = jointNamed(bones, name);
		}
		for (i = 0; i < 6 && w->b[s] < 0 && bones; i++) {
			wsprintfA(name, ball[i], side[s]);
			w->b[s] = jointNamed(bones, name);
		}
	}
	/* the name of the class is kept before its functions: .?AVDarkBukiEntity@@ */
	if (peek(who, &p, 4) && ours(p) && peek(p - 4, &p, 4) && ours(p) && peek(p + 12, &p, 4) && ours(p))
		for (i = 0; i < sizeof w->name - 1 && peek(p + 12 + i, w->name + i, 1) && w->name[i] != '@' && w->name[i] > 32; i++)
			;
	else
		i = 0;
	w->name[i] = 0;
	for (i = 0; w->name[i]; i++)
		if (w->name[i] == 'B' && w->name[i + 1] == 'u')
			w->kind = 2;
		else if (w->name[i] == 'A' && w->name[i + 1] == 'i')
			w->kind = 1;
	say("footprints: %s has the ankles %d and %d, and before them %d and %d", *w->name ? w->name : "somebody", w->a[0], w->a[1], w->b[0], w->b[1]);
}

/* what the game says of the ground below somebody: it chooses the sound of the steps by that */
static const char *groundOf(char *who)
{
	static const char *(__cdecl *name)(int);
	char *m = NULL, *own = NULL;
	int id = -1;
	if (!name)
		name = inGame("?GetMaterialName@@YAPBDH@Z");
	if (!name || !peek(who + 0x5c, &m, 4) || !m || !peek(m + 0x10, &own, 4) || own != who || !peek(m + 0x2c, &id, 4) || id < 0 || id > 200)
		return "";
	m = (char *)name(id);
	return m ? m : "";
}

/* The floor at x, z that is next to the height want. The game's answer is a list
   of all that the line goes through: floors, walls and what only stops a camera,
   in no order. Its filter says what each is, 2 is for floors to walk on. */
static int floorAt(float x, float z, float want, float up, float down, float *is)
{
	float a[3] = { x, want + up, z }, b[3] = { x, want - down, z }, part, c[11], best = 1e9f, l;
	const unsigned char *f = clearWay;
	const char *at, **all;
	u32 i, n, what, only;
	if (!hits(a, b, &part))
		return 0;
	if (f[0xcc] == 0xa1 && f[0xd1] == 0x8b && f[0xd2] == 0x08 && peek(f + 0xcd, &at, 4) && peek(at, &all, 4) && peek(at + 12, &n, 4) && n && n < 256)
		for (only = 2; only < 4 && best > 1e8f; only++) /* the second time anything will do */
			for (i = 0; i < n; i++) {
				if (!peek(all + i, &at, 4) || !peek(at, c, sizeof c) || !peek(at + 0x2c, &what, 4) || (only == 2 && !(what & 2)))
					continue;
				l = c[1] > want ? c[1] - want : want - c[1];
				if (l < best && c[1] < want + up + 0.01f && c[1] > want - down - 0.01f)
					best = l, *is = c[1];
			}
	if (best > 1e8f) {
		if (part <= 0)
			return 0;
		*is = want + up - part * (up + down);
	}
	return 1;
}

static void printGone(u32 i)
{
	for (printsN--; i < printsN; i++)
		prints[i] = prints[i + 1];
}

/* the way to the right of who looks along v, 1 or -1 times this: n x v. The world of a game can be either way round */
static float handed(void)
{
	float r[3];
	cross(eye.u, eye.f, r);
	return along(r, eye.r) < 0 ? -1.0f : 1.0f;
}

/* a print with its middle there, and the toes in the direction x, z */
static void printNew(const float *at, float y, float x, float z, int kind, float foot)
{
	static const float half[] = { 0.158f, 0.128f, 0.138f }; /* of the length of a sole */
	static u32 told;
	Print *m;
	u32 i;
	if (printsN >= PRINTS)
		printGone(0);
	m = &prints[printsN++];
	memset(m, 0, sizeof *m);
	m->at[0] = at[0]; m->at[1] = y; m->at[2] = at[2];
	m->n[1] = 1; /* it is laid on the ground from above. How steep that is, the shader sees */
	m->v[0] = x; m->v[2] = z;
	if (!unit(m->v))
		m->v[0] = 1, m->v[1] = m->v[2] = 0;
	cross(m->n, m->v, m->u); /* to the right */
	unit(m->u);
	if (handed() < 0)
		for (i = 0; i < 3; i++)
			m->u[i] = -m->u[i];
	m->size = half[kind] * 1.25f * printAt[G_SIZE]; /* with some room around it */
	m->seed = chance();
	m->left = 1;
	m->kind = kind;
	m->foot = foot;
	if (!told) {
		told = 1;
		say("footprints: the first one is at %d %d %d cm", (int)(at[0] * 100), (int)(m->at[1] * 100), (int)(at[2] * 100));
	}
}

static int inSnow(Walker *w, float x, float y, float z)
{
	return !lstrcmpiA(groundOf(w->who), "snow") || snowBelow(x, y, z);
}

static void stepOf(Walker *w, u32 s, const float *pos, const float *front, void *model, float dt)
{
	Foot *f = &w->foot[s];
	float a[3], b[3], d[2], l, g, up, mid[3], half = w->kind == 2 ? 0.163f : w->kind ? 0.128f : 0.158f; /* the toes of bare feet are further from the ankle */
	u32 i;
	if (!jointPlace(model, w->a[s], a))
		return;
	for (l = 0, i = 0; i < 3; i++)
		l += (a[i] - pos[i]) * (a[i] - pos[i]);
	if (l > 9)
		return;
	f->t += dt;
	d[0] = a[0] - f->ref[0]; d[1] = a[2] - f->ref[2];
	up = a[1] - f->ref[1];
	if (d[0] * d[0] + d[1] * d[1] > 0.02f * 0.02f || up > 0.03f || up < -0.03f) { /* it is on its way */
		memcpy(f->ref, a, 12);
		f->t = 0;
		f->down = 0;
		return;
	}
	if (f->down || f->t < 0.045f)
		return;
	f->t = 0;
	if (!floorAt(a[0], a[2], a[1] - 0.08f, 0.15f, 0.27f, &g)) /* an ankle is about that high */
		return;
	up = a[1] - g; /* how high an ankle is differs with the shoes, and it is never lower than when somebody stands */
	if (up < w->low)
		w->low = up;
	if (up > w->low + 0.045f)
		return;
	f->down = 1;
	d[0] = front[0]; d[1] = front[1];
	if (jointPlace(model, w->b[s], b)) {
		float x = b[0] - a[0], z = b[2] - a[2];
		l = root(x * x + z * z);
		if (l > 0.035f && l < 0.5f) {
			x /= l; z /= l;
			if (x * d[0] + z * d[1] < -0.2f) /* a heel is behind */
				x = -x, z = -z;
			d[0] = x; d[1] = z;
		}
	}
	for (l = 0, i = 0; i < 3; i++)
		l += (a[i] - f->last[i]) * (a[i] - f->last[i]);
	if (f->any && l < 0.1f * 0.1f && d[0] * f->way[0] + d[1] * f->way[1] > 0.9f)
		return; /* it stands in its own print */
	mid[0] = a[0] + d[0] * half * 0.55f; mid[1] = a[1]; mid[2] = a[2] + d[1] * half * 0.55f; /* the ankle is above the heel */
	if (!inSnow(w, mid[0], g, mid[2]))
		return;
	memcpy(f->last, a, 12);
	f->way[0] = d[0]; f->way[1] = d[1];
	f->any = 1;
	if (floorAt(mid[0], mid[2], g, 0.15f, 0.15f, &l))
		g = l;
	printNew(mid, g, d[0], d[1], w->kind, s ? 1.0f : -1.0f);
}

/* without bones: one print after the other along the way */
static void stepGuess(Walker *w, const float *pos)
{
	float d[2] = { pos[0] - w->was[0], pos[2] - w->was[2] }, l = root(d[0] * d[0] + d[1] * d[1]), p[3], g, s;
	memcpy(w->was, pos, 12);
	if (!(l > 1e-5f) || l > 1)
		return;
	if ((w->walked += l) < 0.72f || !groundAt(pos[0], pos[2], pos[1], 0.3f, 0.15f, &g))
		return;
	w->walked = 0;
	w->side ^= 1;
	s = (w->side ? 0.085f : -0.085f) * handed();
	d[0] /= l; d[1] /= l;
	p[0] = pos[0] + d[1] * s; p[1] = g; p[2] = pos[2] - d[0] * s;
	if (inSnow(w, p[0], g, p[2]))
		printNew(p, g, d[0], d[1], w->kind, w->side ? 1.0f : -1.0f);
}

static void stepsOn(const char *z, float dt)
{
	static char here[64];
	static u32 told;
	const unsigned char *f = inGame("?PrintPlayerPosition@@YAXXZ");
	char *a, *h;
	u32 i, k, most = printAt[G_MOST] > PRINTS - 20 ? PRINTS - 20 : (u32)printAt[G_MOST], alive = 0;
	if (*z && lstrcmpA(z, here)) {
		lstrcpynA(here, z, sizeof here);
		printsN = 0;
		memset(walkers, 0, sizeof walkers);
	}
	findJoints();
	if (dt > 0 && f && f[6] == 0x8b && f[7] == 0x0d && peek(f + 8, &a, 4) && peek(a, &a, 4) && a)
		for (i = 0; i < 4; i++) {
			Walker *w = &walkers[i];
			char *node, *model = NULL, *bones = NULL;
			float p[3], m[16], front[2] = { 0, 1 }, l;
			if (!peek(a + 0x90 + 12 * i, &h, 4) || !h || !peek(h + 0x44, &node, 4) || !node || !peek(node + 0x18, p, 12))
				continue;
			for (l = 0, k = 0; k < 3; k++)
				l += (p[k] - eye.at[k]) * (p[k] - eye.at[k]);
			if (!(l < 1600))
				continue;
			if (!peek(node + 0xb4, &model, 4) || !model || !peek(model + 8, &model, 4) || !model || !peek(model + 0x14, &bones, 4))
				model = bones = NULL;
			if (w->who != h || w->bones != bones) {
				whoIs(w, h, bones);
				memcpy(w->was, p, 12);
			}
			if (i == 0 && told < 24) { /* for whoever wonders why there are none */
				static char last[24];
				const char *on = groundOf(h);
				if (*on && lstrcmpA(on, last)) {
					told++;
					lstrcpynA(last, on, sizeof last);
					say("footprints: the ground is %s in %s", on, z);
				}
			}
			if (!model || !jointWay || w->a[0] < 0 || w->a[1] < 0) {
				stepGuess(w, p);
				continue;
			}
			if (peek(model + 0x90, m, 64)) {
				l = root(m[8] * m[8] + m[10] * m[10]);
				if (l > 1e-3f)
					front[0] = m[8] / l, front[1] = m[10] / l;
			}
			w->low += dt * 0.004f;
			for (k = 0; k < 2; k++)
				stepOf(w, k, p, front, model, dt);
		}
	for (i = 0; i < printsN; i++) {
		prints[i].age += dt;
		if (!prints[i].going && printAt[G_STAY] > 0 && prints[i].age > printAt[G_STAY])
			prints[i].going = 1;
		alive += !prints[i].going;
	}
	for (i = 0; i < printsN && alive > most; i++)
		if (!prints[i].going)
			prints[i].going = 1, alive--;
	for (i = 0; i < printsN;) {
		if (prints[i].going && (prints[i].left -= dt / 15) <= 0) /* the snow fills it */
			printGone(i);
		else
			i++;
	}
}

#define BOX_HIGH 0.3f
/* the sides of its box that face away from the viewer: these cover it once, also when he is inside */
static u32 boxOf(const Print *m, Corner *c)
{
	static const BYTE around[4][2] = { { 0, 0 }, { 1, 0 }, { 1, 1 }, { 0, 1 } }, two[6] = { 0, 1, 2, 0, 2, 3 };
	const float *ax[3] = { m->u, m->v, m->n };
	float mid[3], half[3] = { m->size, m->size, BOX_HIGH }, r[3], far_;
	u32 i, j, k, n = 0, s;
	for (k = 0; k < 3; k++)
		mid[k] = m->at[k] - eye.at[k];
	far_ = along(mid, eye.f);
	if (far_ < -2 * m->size || far_ > 45 || (along(mid, eye.r) - 2 * m->size) / now.x > far_ + 2 * m->size || (-along(mid, eye.r) - 2 * m->size) / now.x > far_ + 2 * m->size ||
	    (along(mid, eye.u) - 2 * m->size) / now.y > far_ + 2 * m->size || (-along(mid, eye.u) - 2 * m->size) / now.y > far_ + 2 * m->size)
		return 0;
	for (i = 0; i < 6; i++) {
		u32 a = i / 2, b = (a + 1) % 3, e = (a + 2) % 3;
		float to = i & 1 ? 1.0f : -1.0f;
		if (along(mid, ax[a]) * to + half[a] <= 0)
			continue;
		for (j = 0; j < 6; j++, n++) {
			const BYTE *q = around[two[j]];
			for (k = 0; k < 3; k++)
				r[k] = mid[k] + ax[a][k] * half[a] * to + ax[b][k] * half[b] * (q[0] ? 1 : -1) + ax[e][k] * half[e] * (q[1] ? 1 : -1);
			c[n].p[0] = along(r, eye.r) / now.x; c[n].p[1] = along(r, eye.u) / now.y; c[n].p[3] = along(r, eye.f); c[n].p[2] = 0.5f * c[n].p[3];
			for (s = 0; s < 2; s++)
				c[n].a[s] = c[n].p[s];
			c[n].a[2] = c[n].p[3]; c[n].a[3] = 1;
			memset(c[n].b, 0, sizeof c[n].b);
		}
	}
	return n;
}

static void inView(const float *w, float *to, float with)
{
	to[0] = along(w, eye.r); to[1] = along(w, eye.u); to[2] = along(w, eye.f); to[3] = with;
}

static void stepsDraw(IDirect3DDevice9 *d)
{
	static Corner c[36];
	static LONGLONG last;
	static int told, looked;
	IDirect3DSurface9 *back = NULL, *to = NULL, *ds = NULL;
	D3DSURFACE_DESC b;
	D3DVIEWPORT9 all = { 0, 0, 0, 0, 0, 1 };
	LONGLONG t = ticks();
	float dt = last ? (float)((double)(t - last) * pace.each / 1000) : 0, home[4][3], k[14][4], r[3], turn = printAt[G_LIGHT] * 0.01745329f;
	u32 i, j, n, h, kept = 0;
	char z[64];
	last = t;
	dt = dt > 0.1f ? 0.1f : dt < 0 ? 0 : dt;
	lookEye();
	if (!swarmVs || !depthTex || !eye.ok || !eye.side || !now.votes || !(now.x > 0) || (h = heroes(home)) == 0)
		return;
	if (menuOpen(0))
		dt = 0;
	zoneAt(12, z);
	if (!clearWay && !looked) { /* without the game's own ground there is none to step on */
		looked = 1;
		findWay();
	}
	solid.wanted = 3;
	snowFine = 1;
	if (!swarmN) /* else they do it, after this */
		solidTurn(z, home, h, dt);
	stepsOn(z, dt);
	if (!printsN || FAILED(IDirect3DDevice9_GetBackBuffer(d, 0, 0, D3DBACKBUFFER_TYPE_MONO, &back)))
		return;
	IDirect3DSurface9_GetDesc(back, &b);
	if (targets(d, &b) && (to = surfaceOf(copy)) != NULL && SUCCEEDED(IDirect3DDevice9_StretchRect(d, back, NULL, to, NULL, D3DTEXF_NONE)) &&
	    (now.inScene || SUCCEEDED(IDirect3DDevice9_BeginScene(d))))
		kept = 1;
	if (kept) {
		if (FAILED(IDirect3DDevice9_GetDepthStencilSurface(d, &ds)))
			ds = NULL;
		keep(d);
		IDirect3DDevice9_SetDepthStencilSurface(d, NULL); /* it is read now */
		all.Width = b.Width;
		all.Height = b.Height;
		IDirect3DDevice9_SetViewport(d, &all);
		for (j = 0; j < PLAIN; j++)
			IDirect3DDevice9_SetRenderState(d, plain[j][0], plain[j][1]);
		IDirect3DDevice9_SetRenderState(d, D3DRS_ALPHABLENDENABLE, 1);
		for (i = 0; i < 3; i++)
			for (j = 0; j < SAMPLER; j++)
				IDirect3DDevice9_SetSamplerState(d, i, samplerStates[j], j < 2 ? D3DTADDRESS_CLAMP : j < 4 ? (i == 1 ? D3DTEXF_POINT : D3DTEXF_LINEAR) : j == 4 && i == 2 ? D3DTEXF_LINEAR : 0);
		IDirect3DDevice9_SetFVF(d, D3DFVF_XYZW | D3DFVF_TEX2 | D3DFVF_TEXCOORDSIZE4(0) | D3DFVF_TEXCOORDSIZE4(1));
		IDirect3DDevice9_SetVertexShader(d, swarmVs);
		IDirect3DDevice9_SetPixelShader(d, printPaint);
		IDirect3DDevice9_SetTexture(d, 0, (IDirect3DBaseTexture9 *)copy);
		IDirect3DDevice9_SetTexture(d, 1, (IDirect3DBaseTexture9 *)depthTex);
		IDirect3DDevice9_SetTexture(d, 2, (IDirect3DBaseTexture9 *)printSoles);
		memset(k, 0, sizeof k);
		k[0][0] = 1.0f / (float)b.Width; k[0][1] = 1.0f / (float)b.Height;
		k[1][0] = now.a; k[1][1] = now.b; k[1][2] = now.x; k[1][3] = now.y;
		r[0] = r[2] = 0; r[1] = 1;
		inView(r, k[8], 0);
		for (i = 0; i < 4; i++) { /* where the heroes stand: nothing on their legs */
			for (j = 0; j < 3; j++)
				r[j] = i < h ? home[i][j] - eye.at[j] : 1e6f;
			inView(r, k[9 + i], 0);
		}
		r[0] = sine(turn) * 0.72f; r[1] = 0.69f; r[2] = cosine(turn) * 0.72f; /* where the light comes from */
		inView(r, k[13], 0);
		IDirect3DDevice9_SetPixelShaderConstantF(d, 0, k[0], 14);
		for (i = 0; i < printsN; i++) {
			const Print *m = &prints[i];
			float q[3];
			if ((n = boxOf(m, c)) == 0)
				continue;
			for (j = 0; j < 3; j++)
				r[j] = m->at[j] - eye.at[j];
			inView(r, k[2], m->left);
			for (j = 0; j < 3; j++)
				q[j] = m->u[j] / m->size;
			inView(q, k[3], m->seed);
			for (j = 0; j < 3; j++)
				q[j] = m->v[j] / m->size;
			inView(q, k[4], m->age);
			inView(m->n, k[5], 1 / BOX_HIGH);
			k[6][0] = (float)m->kind; k[6][1] = m->foot; k[6][2] = m->size; k[6][3] = printAt[G_DEEP] * 0.01f / m->size;
			if (printSoles) { /* which picture, its part of all, and that there is one */
				k[7][0] = (float)((u32)m->kind < solesN ? (u32)m->kind : solesN - 1); k[7][1] = 1.0f / (float)solesN; k[7][2] = 1;
			}
			IDirect3DDevice9_SetPixelShaderConstantF(d, 2, k[2], 6);
			IDirect3DDevice9_DrawPrimitiveUP(d, D3DPT_TRIANGLELIST, n / 3, c, sizeof c[0]);
			if (!told) {
				told = 1;
				say("footprints: the first one is drawn");
			}
		}
		IDirect3DDevice9_SetTexture(d, 0, NULL);
		IDirect3DDevice9_SetTexture(d, 1, NULL);
		IDirect3DDevice9_SetTexture(d, 2, NULL);
		IDirect3DDevice9_SetDepthStencilSurface(d, ds);
		if (ds)
			IDirect3DSurface9_Release(ds);
		putBack(d);
		if (!now.inScene)
			IDirect3DDevice9_EndScene(d);
	}
	if (to)
		IDirect3DSurface9_Release(to);
	IDirect3DSurface9_Release(back);
}
