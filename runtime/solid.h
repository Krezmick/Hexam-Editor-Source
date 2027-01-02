/* What is solid around the heroes, for who flies. The game itself knows only
   the walls that keep the heroes and the camera out, and many roofs, beams and
   pieces of furniture are none. So this is taken from what is drawn: once in a
   while the triangles of a few things in each picture are put into a room of
   small cubes around the hero, until everything has had its turn. What is out
   of view is remembered. Leaves are left out, and so is who has bones. */
#define ROOM 64                       /* cubes to each side */
#define TALL 32
#define CUBE 0.3f
#define PHASES 24                     /* pictures until everything had its turn */
#define ROOM_MOST 6000                /* triangles in one picture */
enum { WALL = 1, FLAT = 2 };          /* what lies flat is a floor when it is low, and a roof when it is high */
static BYTE room[ROOM][TALL][ROOM];   /* how long it is remembered: walls in the lower half of each, what is flat in the upper */
static struct { int lo[3], any, busy, known, told, looked, slow, sweeps; float cost; u32 start, turn, used, wanted, waited, things, triangles, frame; float next; char zone[64]; float who[4][3]; u32 whoN; } solid;

/* And what is overhead, for each square metre, however high it is: the lowest of
   it. Who is below that on all sides is inside, whatever the game says. */
#define LID 64
#define LID_HIGH 60.0f
typedef struct { short x, z; float y; int life; } Lid;
static Lid lids[LID][LID];
static struct { float feet, next, t; int inside, asked, under, all; } lid;

/* Where snow lies, in squares of 4 m. It stays there until the area is left. */
#define SNOWS 32
static struct { short x, z; float y; int is; } snow[SNOWS][SNOWS];

static int floorOf(float v) { int i = (int)v; return (float)i > v ? i - 1 : i; }
static BYTE *cube(int x, int y, int z)
{
	if (x < solid.lo[0] || y < solid.lo[1] || z < solid.lo[2] || x >= solid.lo[0] + ROOM || y >= solid.lo[1] + TALL || z >= solid.lo[2] + ROOM)
		return NULL;
	return &room[z & (ROOM - 1)][y & (TALL - 1)][x & (ROOM - 1)];
}
static void solidMark(const float *p, int flat)
{
	BYTE *c = cube(floorOf(p[0] / CUBE), floorOf(p[1] / CUBE), floorOf(p[2] / CUBE));
	if (c)
		*c |= flat ? 0xf0 : 0x0f;
}
static void solidWall(const float *p, const float *n) /* a wall is a little thick, else one touches it where it lies between two cubes */
{
	float q[3];
	int i, k;
	for (i = -1; i < 2; i += 2) {
		for (k = 0; k < 3; k++)
			q[k] = p[k] + n[k] * 0.09f * (float)i;
		solidMark(q, 0);
	}
}
static int solidAt(const float *p, float roof) /* what is flat counts above that height only */
{
	const BYTE *c = solid.any ? cube(floorOf(p[0] / CUBE), floorOf(p[1] / CUBE), floorOf(p[2] / CUBE)) : NULL;
	return !c ? 0 : *c & 15 ? WALL : *c && p[1] > roof ? FLAT : 0;
}
/* How much of the way is free, from 0 to 1. Who is in such a cube already may leave it. */
static float solidWay(const float *a, const float *b, float roof)
{
	float d[3], l, p[3], t;
	u32 i, k, n;
	int out = 0;
	if (!solid.any)
		return 1;
	for (i = 0; i < 3; i++)
		d[i] = b[i] - a[i];
	l = root(along(d, d));
	n = (u32)(l / (CUBE * 0.45f)) + 1;
	n = n > 200 ? 200 : n;
	for (k = 0; k <= n; k++) {
		t = (float)k / (float)n;
		for (i = 0; i < 3; i++)
			p[i] = a[i] + d[i] * t;
		if (!solidAt(p, roof))
			out = 1;
		else if (out)
			return (float)(k - 1) / (float)n;
	}
	return 1;
}
static int hits(const float *from, const float *to, float *part);
static float lidWay(const float *a, const float *b);
static float cosine(float v);
/* the same with the walls of the game */
static float freeWay(const float *a, const float *b, float roof)
{
	float t = solidWay(a, b, roof), part = lidWay(a, b);
	t = part < t ? part : t;
	return hits(a, b, &part) && part < t ? part : t;
}

static void snowPiece(float w[3][3])
{
	float n[3], p[3], far_ = 0, l;
	int i, j, k, x, z, parts;
	for (i = 0; i < 3; i++) {
		for (k = 0; k < 3; k++)
			n[k] = w[(i + 1) % 3][k] - w[i][k];
		l = along(n, n);
		far_ = l > far_ ? l : far_;
	}
	far_ = root(far_);
	if (!(far_ < 400))
		return;
	parts = 1 + (int)(far_ / 3);
	parts = parts > 40 ? 40 : parts;
	for (i = 0; i <= parts; i++)
		for (j = 0; i + j <= parts; j++) {
			for (k = 0; k < 3; k++)
				p[k] = w[0][k] + ((w[1][k] - w[0][k]) * (float)i + (w[2][k] - w[0][k]) * (float)j) / (float)parts;
			if ((p[0] - solid.who[0][0]) * (p[0] - solid.who[0][0]) + (p[2] - solid.who[0][2]) * (p[2] - solid.who[0][2]) > 30 * 30)
				continue;
			x = floorOf(p[0] / 4); z = floorOf(p[2] / 4);
			snow[z & (SNOWS - 1)][x & (SNOWS - 1)].x = (short)x;
			snow[z & (SNOWS - 1)][x & (SNOWS - 1)].z = (short)z;
			snow[z & (SNOWS - 1)][x & (SNOWS - 1)].y = p[1];
			snow[z & (SNOWS - 1)][x & (SNOWS - 1)].is = 1;
		}
}
static int snowNear(const float *hero)
{
	static int was;
	float r = was ? 20 : 15; /* insects are up to about 10 m away */
	int x, z, is = 0;
	for (z = floorOf((hero[2] - r) / 4); z <= floorOf((hero[2] + r) / 4) && !is; z++)
		for (x = floorOf((hero[0] - r) / 4); x <= floorOf((hero[0] + r) / 4) && !is; x++) {
			float a = ((float)x + 0.5f) * 4 - hero[0], b = ((float)z + 0.5f) * 4 - hero[2];
			int i = z & (SNOWS - 1), k = x & (SNOWS - 1);
			is = snow[i][k].is && snow[i][k].x == x && snow[i][k].z == z && a * a + b * b < r * r && snow[i][k].y < hero[1] + 10 && snow[i][k].y > hero[1] - 10;
		}
	if (is != was) {
		static int said;
		was = is;
		if (said < 20) {
			said++;
			say(is ? "swarm: snow is near, no insects in %s" : "swarm: no snow near any more in %s", solid.zone);
		}
	}
	return is;
}

/* The same, small: what lies below a foot. Only looked for with footprints. */
#define BITS_ 128
#define BIT 0.25f
static struct { short x, z; float y; int is; } snowBits[BITS_][BITS_];
static int snowFine;
static void snowBit(float w[3][3])
{
	float n[3], l = across(w, n), lo[3], hi[3], a, b, su, sv;
	int k, x, z, x0, x1, z0, z1, cx = floorOf(solid.who[0][0] / BIT), cz = floorOf(solid.who[0][2] / BIT);
	for (k = 0; k < 3; k++) {
		lo[k] = w[0][k] < w[1][k] ? w[0][k] : w[1][k]; lo[k] = lo[k] < w[2][k] ? lo[k] : w[2][k];
		hi[k] = w[0][k] > w[1][k] ? w[0][k] : w[1][k]; hi[k] = hi[k] > w[2][k] ? hi[k] : w[2][k];
	}
	if (!(l > 1e-6f) || (n[1] < 0.35f * l && n[1] > -0.35f * l) || lo[1] > solid.who[0][1] + 8 || hi[1] < solid.who[0][1] - 8)
		return;
	if (!(lo[0] < (float)(cx + 56) * BIT && lo[2] < (float)(cz + 56) * BIT && hi[0] > (float)(cx - 56) * BIT && hi[2] > (float)(cz - 56) * BIT))
		return;
	x0 = lo[0] < (float)(cx - 56) * BIT ? cx - 56 : floorOf(lo[0] / BIT); x1 = hi[0] > (float)(cx + 56) * BIT ? cx + 56 : floorOf(hi[0] / BIT);
	z0 = lo[2] < (float)(cz - 56) * BIT ? cz - 56 : floorOf(lo[2] / BIT); z1 = hi[2] > (float)(cz + 56) * BIT ? cz + 56 : floorOf(hi[2] / BIT);
	for (z = z0; z <= z1; z++)
		for (x = x0; x <= x1; x++) {
			su = ((float)x + 0.5f) * BIT - w[0][0]; sv = ((float)z + 0.5f) * BIT - w[0][2];
			a = (sv * (w[2][0] - w[0][0]) - su * (w[2][2] - w[0][2])) / n[1];
			b = (su * (w[1][2] - w[0][2]) - sv * (w[1][0] - w[0][0])) / n[1];
			if (a < 0 || b < 0 || a + b > 1)
				continue;
			k = x & (BITS_ - 1);
			snowBits[z & (BITS_ - 1)][k].x = (short)x;
			snowBits[z & (BITS_ - 1)][k].z = (short)z;
			snowBits[z & (BITS_ - 1)][k].y = w[0][1] + a * (w[1][1] - w[0][1]) + b * (w[2][1] - w[0][1]);
			snowBits[z & (BITS_ - 1)][k].is = 1;
		}
}
static int snowBelow(float px, float y, float pz)
{
	int x = floorOf(px / BIT), z = floorOf(pz / BIT), i = z & (BITS_ - 1), k = x & (BITS_ - 1);
	return snowBits[i][k].is && snowBits[i][k].x == x && snowBits[i][k].z == z && snowBits[i][k].y < y + 0.35f && snowBits[i][k].y > y - 0.35f;
}

static Lid *lidAt(int x, int z, int make)
{
	Lid *l = &lids[z & (LID - 1)][x & (LID - 1)];
	if (l->x == x && l->z == z && l->life > 0)
		return l;
	if (!make)
		return NULL;
	l->x = (short)x; l->z = (short)z; l->y = 1e9f; l->life = 0;
	return l;
}
/* is something above this place? */
static int lidOver(float x, float y, float z)
{
	const Lid *l = lidAt(floorOf(x), floorOf(z), 0);
	return l && l->y > y + 0.5f && l->y < y + LID_HIGH + 5;
}
/* the part of a way up to where it goes through what is overhead */
static float lidWay(const float *a, const float *b)
{
	float high = b[1] - a[1], p, was = 0;
	int x, z, wx = 0, wz = 0, k, n;
	const Lid *l;
	if (high < 0.3f && high > -0.3f)
		return 1;
	n = 4 + (int)((high < 0 ? -high : high) * 3);
	n = n > 80 ? 80 : n;
	for (k = 0; k <= n; k++) {
		p = (float)k / (float)n;
		x = floorOf(a[0] + (b[0] - a[0]) * p); z = floorOf(a[2] + (b[2] - a[2]) * p);
		l = lidAt(x, z, 0);
		p = l ? a[1] + high * p - l->y : 0;
		if (k && l && x == wx && z == wz && ((p > 0 && was < 0) || (p < 0 && was > 0)))
			return (float)(k - 1) / (float)n;
		was = p; wx = x; wz = z;
	}
	return 1;
}
/* and whether nothing at all is above it, as for who comes from the sky */
static int lidOpen(const float *a, const float *b)
{
	int k;
	for (k = 0; k <= 24; k++) {
		float p = (float)k / 24;
		if (lidOver(a[0] + (b[0] - a[0]) * p, a[1] + (b[1] - a[1]) * p, a[2] + (b[2] - a[2]) * p))
			return 0;
	}
	return 1;
}
/* one triangle, in the world: what of it is overhead */
static void lidPiece(float w[3][3])
{
	float n[3], l = across(w, n), lo[3], hi[3], a, b, su, sv, y, low = lid.feet + 2.2f;
	int i, k, x, z, x0, x1, z0, z1, cx = floorOf(solid.who[0][0]), cz = floorOf(solid.who[0][2]);
	for (k = 0; k < 3; k++) {
		lo[k] = w[0][k] < w[1][k] ? w[0][k] : w[1][k]; lo[k] = lo[k] < w[2][k] ? lo[k] : w[2][k];
		hi[k] = w[0][k] > w[1][k] ? w[0][k] : w[1][k]; hi[k] = hi[k] > w[2][k] ? hi[k] : w[2][k];
	}
	if (hi[1] < low || lo[1] > lid.feet + LID_HIGH || !(l > 1e-6f) || (n[1] < 0.12f * l && n[1] > -0.12f * l))
		return; /* below, or as good as upright */
	if (!(lo[0] < (float)(cx + LID / 2) && lo[2] < (float)(cz + LID / 2) && hi[0] > (float)(cx - LID / 2) && hi[2] > (float)(cz - LID / 2)))
		return;
	x0 = lo[0] < (float)(cx - LID / 2 + 1) ? cx - LID / 2 + 1 : floorOf(lo[0]); x1 = hi[0] > (float)(cx + LID / 2 - 1) ? cx + LID / 2 - 1 : floorOf(hi[0]);
	z0 = lo[2] < (float)(cz - LID / 2 + 1) ? cz - LID / 2 + 1 : floorOf(lo[2]); z1 = hi[2] > (float)(cz + LID / 2 - 1) ? cz + LID / 2 - 1 : floorOf(hi[2]);
	for (z = z0; z <= z1; z++)
		for (x = x0; x <= x1; x++)
			for (i = 0; i < 5; i++) { /* five points in each square */
				Lid *at;
				su = (float)x + (i == 1 || i == 3 ? 0.2f : i ? 0.8f : 0.5f) - w[0][0]; sv = (float)z + (i == 1 || i == 2 ? 0.2f : i ? 0.8f : 0.5f) - w[0][2];
				/* n[1] is the area from above: (z1 x2 - x1 z2) */
				a = (sv * (w[2][0] - w[0][0]) - su * (w[2][2] - w[0][2])) / n[1];
				b = (su * (w[1][2] - w[0][2]) - sv * (w[1][0] - w[0][0])) / n[1];
				if (a < 0 || b < 0 || a + b > 1)
					continue;
				y = w[0][1] + a * (w[1][1] - w[0][1]) + b * (w[2][1] - w[0][1]);
				if (y < low || y > lid.feet + LID_HIGH)
					continue;
				at = lidAt(x, z, 1);
				if (at->y < low || y < at->y)
					at->y = y;
				at->life = 15;
			}
}
/* what is in view and was not drawn again is gone after a while */
static void lidDone(void)
{
	int x, z;
	for (z = 0; z < LID; z++)
		for (x = 0; x < LID; x++) {
			Lid *l = &lids[z][x];
			if (l->life >= 15)
				l->life = 14;
			else if (l->life > 0) {
				float r[3] = { (float)l->x + 0.5f - eye.at[0], l->y - eye.at[1], (float)l->z + 0.5f - eye.at[2] }, w = along(r, eye.f), a = along(r, eye.r), b = along(r, eye.u);
				if (w > 0.5f && a < w * now.x * 0.9f && -a < w * now.x * 0.9f && b < w * now.y * 0.9f && -b < w * now.y * 0.9f)
					l->life -= 3;
			}
		}
}
/* Is the hero inside of something? From there it is looked to all sides, up to
   the walls, how much has something overhead. */
static void lidAsk(const float *hero, float dt)
{
	float from[3] = { hero[0], hero[1] + 1.2f, hero[2] };
	int i, k, is;
	lid.feet = hero[1];
	if (!solid.known || (lid.next -= dt) > 0)
		return;
	lid.next = 0.4f;
	lid.under = lid.all = 0;
	for (i = 0; i < 12; i++) {
		float a = (float)i * 0.5235988f, to[3] = { from[0] + sine(a) * 9, from[1], from[2] + cosine(a) * 9 }, far_ = freeWay(from, to, hero[1] + 1.3f) * 9;
		for (k = 1; k <= 9 && (float)k < far_; k++) {
			lid.all++;
			lid.under += lidOver(from[0] + sine(a) * (float)k, hero[1] + 1.7f, from[2] + cosine(a) * (float)k);
		}
	}
	is = lidOver(from[0], hero[1] + 1.7f, from[2]) && lid.under * 100 >= lid.all * (lid.inside ? 60 : 85);
	if (is == lid.inside)
		lid.t = 0;
	else if ((lid.t += 0.4f) > 0.7f || !lid.asked) {
		static int said;
		lid.inside = is;
		lid.t = 0;
		if (said < 40) {
			said++;
			say("swarm: %s, something is overhead at %d of %d places in %s", is ? "this is inside" : "this is outside", lid.under, lid.all, solid.zone);
		}
	}
	lid.asked = 1;
}

/* one triangle, in the world */
static void solidPiece(float w[3][3])
{
	float n[3], e[3], l = across(w, n), lo[3], hi[3], p[3], u, v, su, sv, a, b;
	int i, k, flat, c0, c1;
	for (k = 0; k < 3; k++) {
		lo[k] = w[0][k] < w[1][k] ? w[0][k] : w[1][k]; lo[k] = lo[k] < w[2][k] ? lo[k] : w[2][k];
		hi[k] = w[0][k] > w[1][k] ? w[0][k] : w[1][k]; hi[k] = hi[k] > w[2][k] ? hi[k] : w[2][k];
		if (!(hi[k] >= (float)solid.lo[k] * CUBE && lo[k] < (float)(solid.lo[k] + (k == 1 ? TALL : ROOM)) * CUBE))
			return;
	}
	flat = n[1] > 0.75f * l || n[1] < -0.75f * l;
	for (i = 0; i < 3; i++) {
		e[i] = l > 1e-6f ? n[i] / l : 0;
		solidMark(w[i], flat);
	}
	if (!(l > 1e-6f) || (hi[0] - lo[0] < CUBE * 0.5f && hi[1] - lo[1] < CUBE * 0.5f && hi[2] - lo[2] < CUBE * 0.5f))
		return;
	/* seen from the side where it is the largest, a point for each half of a cube */
	for (k = 0, i = 1; i < 3; i++)
		k = (n[i] < 0 ? -n[i] : n[i]) > (n[k] < 0 ? -n[k] : n[k]) ? i : k;
	c0 = (k + 1) % 3; c1 = (k + 2) % 3;
	for (i = 0; i < 3; i++) {
		a = (float)solid.lo[i] * CUBE; b = (float)(solid.lo[i] + (i == 1 ? TALL : ROOM)) * CUBE;
		lo[i] = lo[i] < a ? a : lo[i]; hi[i] = hi[i] > b ? b : hi[i];
	}
	for (u = lo[c0] + CUBE * 0.25f; u < hi[c0] + CUBE * 0.25f; u += CUBE * 0.5f)
		for (v = lo[c1] + CUBE * 0.25f; v < hi[c1] + CUBE * 0.25f; v += CUBE * 0.5f) {
			su = u - w[0][c0]; sv = v - w[0][c1];
			a = (su * (w[2][c1] - w[0][c1]) - (w[2][c0] - w[0][c0]) * sv) / n[k];
			b = ((w[1][c0] - w[0][c0]) * sv - su * (w[1][c1] - w[0][c1])) / n[k];
			if (a < 0 || b < 0 || a + b > 1)
				continue;
			p[c0] = u; p[c1] = v;
			p[k] = w[0][k] + a * (w[1][k] - w[0][k]) + b * (w[2][k] - w[0][k]);
			if (flat)
				solidMark(p, 1);
			else
				solidWall(p, e);
		}
}

/* something is about to be drawn */
static void solidDraw(IDirect3DDevice9 *d, const Drawn *g)
{
	Mesh h;
	D3DVERTEXBUFFER_DESC vd;
	DWORD on = 1;
	UINT i, q, k, parts;
	LONGLONG from;
	float m[3][4], w[3][3];
	const float *o = now.m;
	int fixed = 1;
	if (now.rhw || now.flat || now.done || !now.onBack || !setVs || leafAt[0] || leafAt[1] || leafAt[2] || leafAt[3] || solid.used >= ROOM_MOST || g->n > 20000)
		return;
	if (((leafStream * 7 + leafIndex * 31 + g->a * 17 + g->n + (u32)g->b * 5 + solid.turn * 7919) * 2654435761u >> 16) % PHASES != frames - solid.start)
		return;
	for (i = 0; i < 8; i++)
		if (setPs && waterOld[i] == setPs)
			return;
	for (i = 0; i < 4; i++)
		if (skyAt[i] != SKY_NONE || skyWorld[i])
			return; /* the sky is no lid */
	if (FAILED(IDirect3DDevice9_GetRenderState(d, D3DRS_ZWRITEENABLE, &on)) || !on || (SUCCEEDED(IDirect3DDevice9_GetRenderState(d, D3DRS_ALPHABLENDENABLE, &on)) && on))
		return; /* a glow, smoke, the sky */
	lookEye();
	if (!eye.ok || !(now.x > 0))
		return;
	for (k = 0; k < 3; k++)
		for (i = 0; i < 4; i++)
			m[k][i] = eye.r[k] * now.x * o[i] + eye.u[k] * now.y * o[4 + i] + eye.f[k] * o[12 + i] + (i == 3 ? eye.at[k] : 0);
	for (k = 0; k < 3; k++) {
		fixed &= m[k][3] < 0.05f && m[k][3] > -0.05f;
		if (!(m[k][3] > -1e6f && m[k][3] < 1e6f))
			return;
	}
	if (!fixed && (m[0][3] - eye.at[0]) * (m[0][3] - eye.at[0]) + (m[1][3] - eye.at[1]) * (m[1][3] - eye.at[1]) + (m[2][3] - eye.at[2]) * (m[2][3] - eye.at[2]) < 0.25f)
		return; /* a sky that goes along with the viewer */
	for (i = 0; i < solid.whoN && !fixed; i++) /* what a hero carries goes along with them */
		if ((m[0][3] - solid.who[i][0]) * (m[0][3] - solid.who[i][0]) + (m[2][3] - solid.who[i][2]) * (m[2][3] - solid.who[i][2]) < 1.2f)
			return;
	from = ticks();
	parts = solid.known ? g->n / 3000 + 1 : 1; /* a large one is looked at in pieces, once it is known */
	parts = parts > 4 ? 4 : parts;
	if (meshOpen(d, g, &h) && !h.skin && SUCCEEDED(IDirect3DVertexBuffer9_GetDesc(h.vb, &vd)) && !(vd.Usage & D3DUSAGE_DYNAMIC)) {
		solid.things++;
		for (i = solid.turn % parts; i < g->n; i += parts) {
			for (q = 0; q < 3; q++) {
				const char *c = meshAt(&h, g, i, q);
				const float *p;
				if (!c)
					goto end;
				p = (const float *)(c + h.place);
				for (k = 0; k < 3; k++)
					w[q][k] = m[k][0] * p[0] + m[k][1] * p[1] + m[k][2] * p[2] + m[k][3];
			}
			solidPiece(w);
			lidPiece(w);
			if (snowAt[0] || snowAt[1] || snowAt[2] || snowAt[3]) {
				snowPiece(w);
				if (snowFine)
					snowBit(w);
			}
		}
		solid.used += g->n / parts;
		solid.triangles += g->n / parts;
	}
end:
	meshShut(&h);
	solid.cost += (float)((double)(ticks() - from) * pace.each);
}

/* the cubes go along with the hero; what is new there is empty */
static void solidMove(const float *hero)
{
	int to[3], k, i, a, b, size;
	for (k = 0; k < 3; k++) {
		size = k == 1 ? TALL : ROOM;
		to[k] = floorOf(hero[k] / CUBE) - (k == 1 ? 10 : ROOM / 2);
		if (solid.any && to[k] - solid.lo[k] < 5 && solid.lo[k] - to[k] < 5)
			to[k] = solid.lo[k];
	}
	for (k = 0; k < 3; k++) {
		size = k == 1 ? TALL : ROOM;
		for (i = to[k]; i < to[k] + size; i++) {
			if (solid.any && i >= solid.lo[k] && i < solid.lo[k] + size)
				continue;
			for (a = 0; a < ROOM; a++)
				if (k == 1)
					memset(room[a][i & (TALL - 1)], 0, ROOM);
				else if (k == 2) {
					memset(room[i & (ROOM - 1)], 0, sizeof room[0]);
					break;
				} else
					for (b = 0; b < TALL; b++)
						room[a][b][i & (ROOM - 1)] = 0;
		}
		solid.lo[k] = to[k];
	}
	solid.any = 1;
}

/* Everything had its turn. What is in view and was not drawn again is gone after a while, as a door that opened. */
static void solidDone(void)
{
	int x, y, z, i;
	u32 full = 0;
	for (z = solid.lo[2]; z < solid.lo[2] + ROOM; z++)
		for (y = solid.lo[1]; y < solid.lo[1] + TALL; y++)
			for (x = solid.lo[0]; x < solid.lo[0] + ROOM; x++) {
				BYTE *c = cube(x, y, z);
				if (!*c)
					continue;
				full++;
				for (i = 0; i < 8; i += 4) {
					int v = *c >> i & 15;
					if (!v)
						continue;
					if (v == 15)
						v = 14;
					else {
						float r[3] = { ((float)x + 0.5f) * CUBE - eye.at[0], ((float)y + 0.5f) * CUBE - eye.at[1], ((float)z + 0.5f) * CUBE - eye.at[2] }, w = along(r, eye.f), a = along(r, eye.r), b = along(r, eye.u);
						if (w > 0.5f && a < w * now.x * 0.9f && -a < w * now.x * 0.9f && b < w * now.y * 0.9f && -b < w * now.y * 0.9f)
							v = v > 3 ? v - 3 : 0;
					}
					*c = (BYTE)((*c & ~(15 << i)) | v << i);
				}
			}
	lidDone();
	if (!solid.told && solid.things) {
		solid.told = 1;
		say("swarm: what is solid is known, %u of %u cubes, from %u things with %u triangles", full, ROOM * ROOM * TALL, solid.things, solid.triangles);
	}
	solid.things = solid.triangles = 0;
}

/* once for a picture */
static void solidTurn(const char *zone_, float (*home)[3], u32 h, float dt)
{
	if (!solid.wanted) {
		solid.busy = 0;
		return;
	}
	solid.wanted--;
	solid.waited++;
	if (lstrcmpA(zone_, solid.zone)) {
		lstrcpynA(solid.zone, zone_, sizeof solid.zone);
		solid.any = solid.known = solid.busy = 0;
		solid.waited = 0;
		solid.next = 0;
		memset(lids, 0, sizeof lids);
		memset(snow, 0, sizeof snow);
		memset(snowBits, 0, sizeof snowBits);
		memset(&lid, 0, sizeof lid);
	}
	solid.whoN = h > 4 ? 4 : h;
	memcpy(solid.who, home, solid.whoN * sizeof solid.who[0]);
	solidMove(home[0]);
	lidAsk(home[0], dt);
	solid.used = 0;
	if (solid.known && solid.cost * 100 > (float)solid.slow)
		solid.slow = (int)(solid.cost * 100);
	solid.cost = 0;
	if (solid.busy) {
		if (frames + 1 - solid.start >= PHASES) {
			solidDone();
			if (++solid.sweeps == 40)
				say("swarm: looking for what is solid took %u hundredths of a ms in the slowest picture", solid.slow);
			solid.busy = 0;
			solid.known = 1;
			solid.next = 0.9f;
		}
	} else if ((solid.next -= dt) <= 0) {
		solid.busy = 1;
		solid.turn++;
		solid.start = frames + 1;
	}
}
static int solidKnown(void) { return solid.known || solid.waited > 4 * PHASES; }
