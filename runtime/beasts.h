/* ------------------------------------------------- fish, lizards, snakes */
/* Part of d3d9.c. A swarm with "Fish", "Lizards" or "Snakes" in its
   shader is made of these. Like the birds they keep together in groups, near the
   heroes but not too near, and make off when somebody comes too close.
   Lizards lie still, dart, and lie still again. Snakes wind along the ground: each
   part of them goes where the head has been. Fish swim below the surface of the
   water that the game draws, and jump out of it now and then. */
enum { BIRD = 1, FISH, LIZARD = 4, SNAKE }; /* 3 is not used any more */
#define TRAIL 40
#define BEAST_CORNERS 1100
typedef struct {
	float at[3];              /* below the head of a snake, else below the middle; of a fish the middle itself */
	float yaw, face, speed, go, t, seed, in, beat, look, turn, up, lay, bend, pitch, slope, ground, step, home, deep, rise, wind, went;
	float trail[TRAIL][3], ring[2][4];  /* where a snake has been, and rings on the water: x, y, z, how long ago */
	float stand[3], still, sloped; /* since when it is around there, and the way it had when the slope was asked */
	float den[3], peek;        /* where it is at home now, and when it is asked again whether it is seen */
	int mode, hand, lost, jumps, turnRing, stuck, seen, fades;
} Beast;
static Beast beasts[SWARMS][BIRD_MOST];
enum { WAITS = LEAVES + 1 };
static u32 noPlace[6];

/* The water around the hero, from the pieces the game draws: how high it is in
   each square of a grid. It is looked at once in a while. In the sea there are
   waves, which the game works out anew for every picture: pond is the middle
   between them, and pondHigh how high they went lately. */
#define POND 48
#define POND_CELL 0.75f
static float pond[2][POND][POND], pondHigh[2][POND][POND], pondFrom[2][2];
static int pondNow, pondBusy, pondWanted;
static u32 pondCells, pondTold;
static float pondClock;
static DWORD readWay(DWORD usage);
static int eyeOf(const float *m, float *p);

static void pondPiece(const float *a, const float *b, const float *c, const float *o)
{
	float (*to)[POND] = pond[pondNow ^ 1], *from = pondFrom[pondNow ^ 1];
	float x[3] = { a[0] + o[0] - from[0], b[0] + o[0] - from[0], c[0] + o[0] - from[0] }, z[3] = { a[2] + o[2] - from[1], b[2] + o[2] - from[1], c[2] + o[2] - from[1] };
	float d = (x[1] - x[0]) * (z[2] - z[0]) - (x[2] - x[0]) * (z[1] - z[0]), lo[2], hi[2];
	int i, j, i0, i1, j0, j1;
	if (!(d > 1e-6f || d < -1e-6f))
		return;
	lo[0] = x[0] < x[1] ? x[0] : x[1]; lo[0] = lo[0] < x[2] ? lo[0] : x[2];
	hi[0] = x[0] > x[1] ? x[0] : x[1]; hi[0] = hi[0] > x[2] ? hi[0] : x[2];
	lo[1] = z[0] < z[1] ? z[0] : z[1]; lo[1] = lo[1] < z[2] ? lo[1] : z[2];
	hi[1] = z[0] > z[1] ? z[0] : z[1]; hi[1] = hi[1] > z[2] ? hi[1] : z[2];
	if (!(hi[0] > 0 && hi[1] > 0 && lo[0] < POND * POND_CELL && lo[1] < POND * POND_CELL))
		return;
	i0 = lo[0] <= 0 ? 0 : (int)(lo[0] / POND_CELL); i1 = hi[0] >= POND * POND_CELL ? POND - 1 : (int)(hi[0] / POND_CELL);
	j0 = lo[1] <= 0 ? 0 : (int)(lo[1] / POND_CELL); j1 = hi[1] >= POND * POND_CELL ? POND - 1 : (int)(hi[1] / POND_CELL);
	for (j = j0; j <= j1; j++)
		for (i = i0; i <= i1; i++) {
			float px = ((float)i + 0.5f) * POND_CELL - x[0], pz = ((float)j + 0.5f) * POND_CELL - z[0];
			float u = (px * (z[2] - z[0]) - (x[2] - x[0]) * pz) / d, v = ((x[1] - x[0]) * pz - px * (z[1] - z[0])) / d, y;
			if (u < 0 || v < 0 || u + v > 1)
				continue;
			y = a[1] + o[1] + (b[1] - a[1]) * u + (c[1] - a[1]) * v;
			if (to[j][i] < -1e8f)
				pondCells++;
			if (y > to[j][i]) /* the uppermost */
				to[j][i] = y;
		}
}

/* a piece of water is about to be drawn */
static void pondDraw(IDirect3DDevice9 *d, const Drawn *g)
{
	IDirect3DVertexBuffer9 *vb = NULL;
	IDirect3DIndexBuffer9 *ib = NULL;
	D3DVERTEXBUFFER_DESC vd;
	D3DINDEXBUFFER_DESC id;
	UINT at = 0, z = 0, i, q, all;
	void *lv = NULL, *lx = NULL;
	float e[3], o[3];
	int wide = 0;
	if (!setPs) /* the empty places of the list are no water */
		return;
	for (i = 0; i < 8 && waterOld[i] != setPs; i++)
		;
	if (i == 8 || g->n > 20000 || g->t < D3DPT_TRIANGLELIST || !eye.ok || !eyeOf(now.m, e))
		return;
	for (i = 0; i < 3; i++) { /* water that has a place of its own */
		o[i] = eye.at[i] - e[i];
		if (!(o[i] > -1e5f && o[i] < 1e5f))
			return;
	}
	if (along(o, o) < 1.5f) /* that is only how far the viewer went since the last picture */
		o[0] = o[1] = o[2] = 0;
	if (FAILED(IDirect3DDevice9_GetStreamSource(d, 0, &vb, &at, &z)) || !vb || z < 12 || FAILED(IDirect3DVertexBuffer9_GetDesc(vb, &vd)) || FAILED(IDirect3DVertexBuffer9_Lock(vb, 0, 0, &lv, readWay(vd.Usage))) || !lv)
		goto end;
	all = (vd.Size - (at < vd.Size ? at : vd.Size)) / z;
	if (g->indexed && (FAILED(IDirect3DDevice9_GetIndices(d, &ib)) || !ib || FAILED(IDirect3DIndexBuffer9_GetDesc(ib, &id)) || FAILED(IDirect3DIndexBuffer9_Lock(ib, 0, 0, &lx, readWay(id.Usage))) || !lx))
		goto end;
	if (g->indexed) {
		wide = id.Format == D3DFMT_INDEX32;
		if ((g->a + (g->t == D3DPT_TRIANGLELIST ? 3 * g->n : g->n + 2)) * (wide ? 4 : 2) > id.Size)
			goto end;
	}
	for (i = 0; i < g->n; i++) {
		const float *p[3];
		for (q = 0; q < 3; q++) {
			UINT n = g->t == D3DPT_TRIANGLELIST ? i * 3 + q : g->t == D3DPT_TRIANGLEFAN ? (q ? i + q : 0) : i + q;
			INT k = g->indexed ? (INT)(wide ? ((const u32 *)lx)[g->a + n] : ((const WORD *)lx)[g->a + n]) + g->b : (INT)(g->a + n);
			if (k < 0 || (UINT)k >= all)
				goto end;
			p[q] = (const float *)((const char *)lv + at + (UINT)k * z);
		}
		pondPiece(p[0], p[1], p[2], o);
	}
end:
	if (lx) IDirect3DIndexBuffer9_Unlock(ib);
	if (ib) IDirect3DIndexBuffer9_Release(ib);
	if (lv) IDirect3DVertexBuffer9_Unlock(vb);
	if (vb) IDirect3DVertexBuffer9_Release(vb);
}

static int waterAt(float x, float z, float *y)
{
	float a = (x - pondFrom[pondNow][0]) / POND_CELL, b = (z - pondFrom[pondNow][1]) / POND_CELL;
	if (!(a >= 0 && b >= 0 && a < POND && b < POND))
		return 0;
	*y = pond[pondNow][(int)b][(int)a];
	return *y > -1e8f;
}

/* How high the waves go around there, and a little more, as they are not looked at all the time. */
static float crestAt(float x, float z, float level)
{
	int a = (int)((x - pondFrom[pondNow][0]) / POND_CELL), b = (int)((z - pondFrom[pondNow][1]) / POND_CELL), i, j;
	float top = level;
	for (j = b - 2; j <= b + 2; j++)
		for (i = a - 2; i <= a + 2; i++)
			if (i >= 0 && j >= 0 && i < POND && j < POND && pond[pondNow][j][i] > -1e8f && pondHigh[pondNow][j][i] > top && pondHigh[pondNow][j][i] < level + 2)
				top = pondHigh[pondNow][j][i];
	return top + 0.6f * (top - level);
}

/* another area has other water, and at the start none is known; also asked while there are no fish */
static void pondArea(const char *zone_)
{
	static char was[64];
	static int any;
	u32 i, j;
	if (!any || lstrcmpA(zone_, was)) {
		any = 1;
		lstrcpynA(was, zone_, sizeof was);
		for (i = 0; i < 2 * POND; i++)
			for (j = 0; j < POND; j++)
				pond[i / POND][i % POND][j] = -1e9f;
		pondBusy = 0;
		pondClock = 0;
	}
}

/* once for a picture: is what was gathered to be used, and is it time to gather? */
static void pondTurn(const float *hero, float dt)
{
	u32 i, j;
	if (pondBusy) {
		pondBusy = 0;
		if (pondCells) {
			for (j = 0; j < POND; j++) /* the game draws only what is in view, so the rest is still as it was */
				for (i = 0; i < POND; i++) {
					float x = pondFrom[pondNow ^ 1][0] + ((float)i + 0.5f) * POND_CELL, z = pondFrom[pondNow ^ 1][1] + ((float)j + 0.5f) * POND_CELL;
					float y, *is = &pond[pondNow ^ 1][j][i], *top = &pondHigh[pondNow ^ 1][j][i], high;
					*top = *is;
					if (!waterAt(x, z, &y))
						continue;
					high = pondHigh[pondNow][(int)((z - pondFrom[pondNow][1]) / POND_CELL)][(int)((x - pondFrom[pondNow][0]) / POND_CELL)];
					if (*is < -1e8f) {
						*is = y;
						*top = high;
					} else if (*is - y < 2 && y - *is < 2) {
						*top = *is > high - 0.01f ? *is : high - 0.01f;
						*is = y + (*is - y) * 0.25f;
					}
				}
			pondNow ^= 1;
			if (!pondTold) {
				pondTold = 1;
				say("fish: water around the hero is known, %u of %u squares", pondCells, POND * POND);
			}
		}
	}
	if ((pondClock -= dt) > 0 || !eye.ok)
		return;
	pondClock = 0.7f;
	pondBusy = 1;
	pondCells = 0;
	pondFrom[pondNow ^ 1][0] = (float)((int)(hero[0] / POND_CELL) - POND / 2) * POND_CELL; /* the squares of both lie on each other */
	pondFrom[pondNow ^ 1][1] = (float)((int)(hero[2] / POND_CELL) - POND / 2) * POND_CELL;
	for (j = 0; j < POND; j++)
		for (i = 0; i < POND; i++)
			pond[pondNow ^ 1][j][i] = -1e9f;
}

/* Is there enough water for a fish? low is how far down it can go. */
static int swims(float x, float z, float *y, float *low)
{
	float g;
	if (!waterAt(x, z, y))
		return 0;
	*low = *y - 6;
	if (groundAt(x, z, *y, 0.05f, 6, &g))
		*low = g + 0.06f;
	return *y - *low > 0.22f;
}

static float away2(const float *a, const float *b) { return (a[0] - b[0]) * (a[0] - b[0]) + (a[2] - b[2]) * (a[2] - b[2]); }
static int isSeen(const float *p) /* would the viewer see somebody appear there? */
{
	float r[3], k;
	u32 i;
	for (i = 0; i < 3; i++)
		r[i] = p[i] - eye.at[i] + (i == 1 ? 0.15f : 0);
	k = along(r, eye.f);
	if (k < 0.1f || along(r, eye.r) > k * now.x * 1.1f || -along(r, eye.r) > k * now.x * 1.1f || along(r, eye.u) > k * now.y * 1.1f || -along(r, eye.u) > k * now.y * 1.1f)
		return 0;
	return !hitsAt(eye.at[0], eye.at[1], eye.at[2], p[0], p[1] + 0.15f, p[2]);
}

/* A place for a group, one try for a picture. */
static int findHome(u32 s, u32 f, int kind, const float *n, const float *hero, const float *fast, const float *before, int first)
{
	float a = chance() * 6.2831853f, most = n[S_RADIUS] > n[S_SHY] + 2 ? n[S_RADIUS] : n[S_SHY] + 2, r = n[S_SHY] + 0.8f + root(chance()) * (most - n[S_SHY] - 0.8f), y, y2, p[3], low;
	float *spot = flock[s][f].spot;
	u32 i;
	if (kind != FISH) { /* not so near that it would run at once */
		low = n[S_SHY] * (0.55f + 0.16f * root(fast[0] * fast[0] + fast[1] * fast[1])) + 2;
		r = r < low ? low + chance() : r;
	}
	if (chance() < 0.75f) /* mostly where one looks */
		a = towards(eye.f[0], eye.f[2]) + (chance() + chance() - 1) * 0.85f;
	p[0] = hero[0] + fast[0] * 1.2f + sine(a) * r; p[2] = hero[2] + fast[1] * 1.2f + cosine(a) * r;
	if (kind == FISH) {
		if (!swims(p[0], p[2], &y, &low))
			return noPlace[0]++, 0;
		if (y > hero[1] + 1.5f || y < hero[1] - 12)
			return noPlace[1]++, 0;
		spot[0] = p[0]; spot[1] = y; spot[2] = p[2];
		return 1;
	}
	if (!groundAt(p[0], p[2], hero[1], 1.6f, 2, &y))
		return noPlace[0]++, 0;
	if (y < before[0] - 0.5f || y > before[1] + 1.2f)
		return noPlace[1]++, 0;
	p[1] = y;
	if (hitsAt(hero[0], hero[1] + 1.2f, hero[2], p[0], y + 0.4f, p[2]))
		return noPlace[2]++, 0;
	for (i = 0; i < 4; i++)
		if (!groundAt(p[0] + (i & 1 ? 0.4f : -0.4f), p[2] + (i & 2 ? 0.4f : -0.4f), y, 0.6f, 0.6f, &y2) || y2 - y > 0.32f || y - y2 > 0.32f)
				return noPlace[4]++, 0;
	if (!first && isSeen(p) && away2(p, eye.at) < (n[S_SIZE] > 60 ? 12 * 12 : 8.5f * 8.5f))
		return noPlace[5]++, 0; /* nobody appears before the eyes of the viewer */
	memcpy(spot, p, 12);
	return 1;
}

/* Has it got into a wall since the last few centimetres? Then it is back where it was. */
static int blocked(Beast *b)
{
	float *was = b->ring[0];
	if (was[3] > 0 && hitsAt(was[0], was[1] + 0.12f, was[2], b->at[0], b->at[1] + 0.12f, b->at[2])) {
		memcpy(b->at, was, 12);
		b->speed = 0;
		return 1;
	}
	memcpy(was, b->at, 12);
	was[3] = 1;
	return 0;
}
/* where its feet are to be, asked every few centimetres */
static int stepOn(Beast *b, float size)
{
	float x = sine(b->yaw), z = cosine(b->yaw), y, y2, y3;
	if (!groundAt(b->at[0], b->at[2], b->at[1], 0.4f, 0.6f, &y)) {
		b->slope = 0;
		return 0;
	}
	b->ground = y;
	b->sloped = b->yaw;
	b->slope = 0;
	size *= 0.4f;
	if (!groundAt(b->at[0] + x * size, b->at[2] + z * size, y, 0.25f, 0.25f, &y2))
		y2 = y;
	if (!groundAt(b->at[0] - x * size, b->at[2] - z * size, y, 0.25f, 0.25f, &y3))
		y3 = y;
	b->slope = (y2 - y3) / (2 * size);
	if (b->slope > 0.9f || b->slope < -0.9f)
		b->slope = b->slope < 0 ? -0.9f : 0.9f;
	if ((y2 + y3) / 2 > y) /* over a hollow */
		b->ground = (y2 + y3) / 2;
	return 1;
}
/* can it go on in that direction? */
static int free1(const Beast *b, float face, float far_)
{
	float x = b->at[0] + sine(face) * far_, z = b->at[2] + cosine(face) * far_, y;
	return groundAt(x, z, b->at[1], 0.4f, 0.45f, &y) && !hitsAt(b->at[0], b->at[1] + 0.14f, b->at[2], x, y + 0.14f, z); /* up the slope, where there is one */
}
static void turnTo(Beast *b, float face, float far_) /* there, or as near to it as something in the way lets it */
{
	u32 i;
	float side = chance() < 0.5f ? -1.0f : 1.0f;
	for (i = 0; i < 8; i++) {
		float a = face + side * (i & 1 ? 1.0f : -1.0f) * (float)((i + 1) / 2) * 0.75f;
		if (free1(b, a, far_)) {
			b->face = turned(turned(a));
			return;
		}
	}
	b->face = turned(face + 3.14159265f);
}

/* how somebody on the ground gets on, for a picture */
static void walkOn(Beast *b, float size, float dt)
{
	float k = turned(b->face - b->yaw), most = dt * (b->mode == LEAVES ? 11 : 7);
	k = k > most ? most : k < -most ? -most : k;
	b->yaw = turned(b->yaw + k);
	b->bend = near1(b->bend, dt > 1e-4f ? k / dt * 0.12f : 0, dt * 9);
	k = turned(b->face - b->yaw);
	k = b->go * (k > 0.5f || k < -0.5f ? 0.2f : 1); /* first it turns */
	b->speed = near1(b->speed, k, dt * (k > b->speed ? 14 : 24));
	b->at[0] += sine(b->yaw) * b->speed * dt;
	b->at[2] += cosine(b->yaw) * b->speed * dt;
	b->step += b->speed * dt;
	b->beat += b->speed * dt / size * 6.2831853f * 2.2f;
	b->ground += b->slope * b->speed * dt; /* up and down with the way, not after it */
	b->at[1] = near1(b->at[1] + b->slope * b->speed * dt, b->ground, dt * 14);
	b->pitch = near1(b->pitch, b->slope, dt * 14);
	k = turned(b->yaw - b->sloped);
	if (k > 0.25f || k < -0.25f) /* it has turned, so another part of the slope is below its head */
		stepOn(b, size * 0.7f);
	if (b->go > 0) { /* does it get anywhere? */
		b->still += dt;
		if (b->still > 1.2f) {
			int far_ = away2(b->at, b->stand) > 0.35f * 0.35f;
			b->still = 0;
			b->stand[0] = b->at[0]; b->stand[2] = b->at[2];
			if (far_) {
				b->stuck = 0;
				goto fine;
			}
			b->ring[0][3] = 0; /* where it was before may be inside of something */
			b->face = turned(b->yaw + (chance() < 0.5f ? 2.2f : -2.2f));
			if (++b->stuck > 1) { /* it goes, and comes back elsewhere */
				b->mode = LEAVES;
				b->t = 10;
			}
		}
	}
fine:
	b->look = near1(b->look, b->turn, dt * 10);
}

static void lizardOn(Beast *b, const float *n, const float *spot, float dt)
{
	if (b->step > 0.08f || b->lost < 0) {
		b->step = 0;
		b->lost = 0;
		if (blocked(b) || !stepOn(b, 0.2f) || !free1(b, b->face, 0.2f))
			turnTo(b, b->face, 0.3f);
	}
	if (b->mode == LEAVES || (b->t -= dt) > 0)
		return;
	if (b->go > 0 || b->up > 0) {
		b->go = 0;
		b->up = 0;
		b->t = 0.6f + 5.5f * chance() * chance();
		b->turn = (chance() - 0.5f) * 0.9f;
	} else if (chance() < 0.3f) { /* shows itself, up and down on its front legs */
		b->up = 1;
		b->t = 1.2f + chance();
	} else {
		float a = away2(b->at, spot) > 2.2f * 2.2f ? towards(spot[0] - b->at[0], spot[2] - b->at[2]) + (chance() - 0.5f) : b->face + (chance() - 0.5f) * 3;
		turnTo(b, a, 0.35f);
		b->turn = 0;
		if (chance() < 0.7f) {
			b->go = n[S_SPEED] * (1.1f + 0.9f * chance());
			b->t = 0.12f + 0.3f * chance();
		} else {
			b->go = n[S_SPEED] * 0.22f;
			b->t = 0.6f + 1.2f * chance();
		}
	}
}

/* its head winds from side to side, and the rest of it follows */
static void snakeOn(Beast *b, const float *n, const float *spot, const float *who, float close, float dt)
{
	float size = n[S_SIZE] / 100, gap = size / (TRAIL - 2), way, k;
	int alert = b->mode != LEAVES && close < 1.1f;
	b->turn = alert ? turned(towards(who[0] - b->at[0], who[2] - b->at[2]) - b->yaw) : 0;
	b->turn = b->turn > 0.9f ? 0.9f : b->turn < -0.9f ? -0.9f : b->turn;
	b->look = near1(b->look, b->turn, dt * 4);
	b->up = near1(b->up, alert ? 1 : 0, dt * 3);
	if (b->mode != LEAVES && (b->t -= dt) <= 0) {
		if (b->go > 0) {
			b->go = 0;
			b->t = 2 + 7 * chance();
		} else {
			b->go = n[S_SPEED] * (0.22f + 0.16f * chance());
			b->t = 5 + 9 * chance();
			b->home = away2(b->at, spot) > 9 ? towards(spot[0] - b->at[0], spot[2] - b->at[2]) : b->home + (chance() - 0.5f) * 1.6f;
		}
	}
	b->speed = near1(b->speed, alert ? 0 : b->go, dt * 4);
	way = b->speed * dt;
	b->wind += way / size * 6.2831853f * 2.1f;
	k = turned(b->home + 0.85f * sine(b->wind) - b->yaw);
	b->yaw = turned(b->yaw + k * (way / size * 14 > 1 ? 1 : way / size * 14));
	b->at[0] += sine(b->yaw) * way;
	b->at[2] += cosine(b->yaw) * way;
	b->step += way;
	if (b->step > 0.07f || b->lost < 0) {
		b->step = 0;
		b->lost = 0;
		if (!stepOn(b, 0.2f) || !free1(b, b->home, 0.35f)) {
			float was = b->face;
			turnTo(b, b->home, 0.5f);
			b->home = b->face;
			b->face = was;
		}
	}
	b->at[1] = near1(b->at[1], b->ground, way * 20);
	b->went += way;
	while (b->went >= gap) {
		u32 i;
		for (i = TRAIL - 1; i; i--)
			memcpy(b->trail[i], b->trail[i - 1], 12);
		b->went -= gap;
		b->trail[0][0] = b->at[0] - sine(b->yaw) * b->went; b->trail[0][1] = b->at[1]; b->trail[0][2] = b->at[2] - cosine(b->yaw) * b->went;
	}
}

static void ringAt(Beast *b, float y)
{
	float *r = b->ring[b->turnRing ^= 1];
	r[0] = b->at[0]; r[1] = y; r[2] = b->at[2]; r[3] = 1e-3f;
}
static void fishOn(Beast *b, u32 s, u32 first, u32 end, const float *n, const float *spot, const float *who, float dt)
{
	float x = spot[0] - b->at[0], z = spot[2] - b->at[2], y, low, k, l = root(x * x + z * z) + 1e-3f, size = n[S_SIZE] / 100, want;
	u32 j;
	for (j = 0; j < 2; j++)
		if (b->ring[j][3] > 0 && (b->ring[j][3] += dt) > 1.6f)
			b->ring[j][3] = 0;
	if (b->jumps == 3) { /* up to the surface, faster and faster */
		b->rise = near1(b->rise, 2.6f, dt * 6);
		b->at[0] += sine(b->yaw) * b->speed * dt; b->at[1] += b->rise * dt; b->at[2] += cosine(b->yaw) * b->speed * dt;
		b->pitch = near1(b->pitch, 1.2f, dt * 7);
		b->beat += dt * 38;
		if (b->at[1] > b->ground - 0.02f) {
			b->jumps = 1;
			b->rise = 2.1f + 1.1f * chance();
			ringAt(b, b->ground);
		}
		return;
	}
	if (b->jumps) {
		b->rise -= 9.8f * dt;
		b->at[0] += sine(b->yaw) * b->speed * dt; b->at[1] += b->rise * dt; b->at[2] += cosine(b->yaw) * b->speed * dt;
		b->pitch = b->rise / (b->speed > 0.4f ? b->speed : 0.4f);
		b->pitch = b->pitch > 1.6f ? 1.6f : b->pitch < -1.6f ? -1.6f : b->pitch;
		b->beat += dt * 38;
		if (b->rise < 0 && b->jumps == 1 && b->at[1] < b->ground) {
			b->jumps = 2;
			ringAt(b, b->ground);
		}
		if (b->rise < 0 && b->at[1] < b->ground - b->deep) {
			b->jumps = 0;
			b->rise = 0;
		}
		return;
	}
	x /= l; z /= l;
	if (b->mode == LEAVES) {
		x = b->at[0] - who[0]; z = b->at[2] - who[2];
		k = root(x * x + z * z) + 1e-3f;
		x /= k; z /= k;
	} else {
		k = l > 1.5f ? 1 : l / 1.5f;
		x = x * k + sine(b->yaw) * 0.7f; z = z * k + cosine(b->yaw) * 0.7f;
	}
	for (j = first; j < end; j++) { /* not into each other, and mostly the way the others go */
		const Beast *o = &beasts[s][j];
		if (o == b || (o->mode != STANDS && o->mode != LEAVES))
			continue;
		k = root(away2(o->at, b->at)) + 1e-3f;
		if (k < size * 1.3f) {
			x += (b->at[0] - o->at[0]) / k * 0.9f; z += (b->at[2] - o->at[2]) / k * 0.9f;
		} else if (k < 2) {
			x += sine(o->yaw) * 0.12f; z += cosine(o->yaw) * 0.12f;
		}
	}
	b->face = towards(x, z);
	b->step += dt;
	if (b->step > 0.12f || b->lost < 0) { /* the shore is ahead */
		float ahead = 0.35f + b->speed * 0.5f;
		b->step = 0;
		b->lost = 0;
		if (swims(b->at[0], b->at[2], &y, &low)) {
			b->ground = y;
			b->home = low;
		} else
			b->lost = 1;
		if (!swims(b->at[0] + sine(b->yaw) * ahead, b->at[2] + cosine(b->yaw) * ahead, &y, &low)) {
			for (j = 1; j < 8; j++) {
				k = b->yaw + (j & 1 ? 0.7f : -0.7f) * (float)((j + 1) / 2);
				if (swims(b->at[0] + sine(k) * ahead, b->at[2] + cosine(k) * ahead, &y, &low))
					break;
			}
			b->turn = j < 8 ? turned(turned(k)) : turned(b->yaw + 3);
			b->hand = 3; /* for so many looks */
		} else if (b->hand > 0)
			b->hand--;
	}
	if (b->hand > 0)
		b->face = b->turn;
	k = turned(b->face - b->yaw);
	want = dt * (b->mode == LEAVES || b->hand > 0 ? 7 : 2.6f);
	b->yaw = turned(b->yaw + (k > want ? want : k < -want ? -want : k));
	b->bend = near1(b->bend, k > 1 ? 1 : k < -1 ? -1 : k, dt * 6);
	if (b->mode != LEAVES && (b->t -= dt) < 0) {
		b->t = 0.7f + 2 * chance();
		b->go = n[S_SPEED] * (chance() < 0.2f ? 0.95f : 0.25f + 0.35f * chance());
		b->deep = n[S_LOW] + (n[S_HIGH] - n[S_LOW]) * chance();
	}
	b->speed = near1(b->speed, b->mode == LEAVES ? n[S_SPEED] * 2.6f : b->go + (l > 3 ? 0.5f : 0), dt * (b->mode == LEAVES ? 9 : 2));
	b->beat += dt * (5 + 17 * b->speed);
	b->at[0] += sine(b->yaw) * b->speed * dt;
	b->at[2] += cosine(b->yaw) * b->speed * dt;
	y = b->ground - b->deep - (b->mode == LEAVES ? 0.4f : 0);
	y = y < b->home ? b->home : y;
	y = y > b->ground - size * 0.14f ? b->ground - size * 0.14f : y;
	k = near1(b->at[1], y, dt * 1.6f);
	b->pitch = near1(b->pitch, dt > 1e-4f ? (k - b->at[1]) / dt / (b->speed + 0.2f) : 0, dt * 5);
	b->at[1] = k;
	if (b->mode == STANDS && n[S_JUMP] > 0 && b->in >= 1 && b->ground - b->home > 0.45f && chance() < dt * n[S_JUMP] / 60 / (float)(end - first ? end - first : 1)) {
		b->jumps = 3;
		b->rise = 0.2f;
		b->speed = 0.9f + 0.7f * chance();
		b->deep = 0.25f;
	}
}

/* From here on it is about how they look. A body is a tube around a line of
   points from the nose to the end; At.x goes around it, At.y along it. */
#define AROUND6 6
static float nearer;                  /* who lies flat on the ground is drawn as if it were a little nearer, so that no blade and no bump of it covers them */
static float waterTop = -1e9f; /* fish are seen through this: they lie as deep in the picture as the highest waves there */
static int drawnAt(Corner *c, const float *at, float u, float v, float part, float seed, float light, float seen, float side)
{
	float k, w;
	if (!corner(c, at, u, v, part, seed, light, seen, side))
		return 0;
	if (nearer > 0) {
		w = c->p[3] - nearer * (0.02f + 0.012f * c->p[3]);
		c->p[2] = (now.a + now.b / (w > 0.11f ? w : 0.11f)) * c->p[3];
	}
	if (waterTop > -1e8f)
		c->b[3] = c->p[3]; /* how far away it really is: the shader leaves out what is behind the ground */
	if (waterTop > -1e8f && at[1] < waterTop && eye.at[1] > waterTop + 0.05f) {
		k = (eye.at[1] - waterTop) / (eye.at[1] - at[1]);
		w = c->p[3] * k - 0.25f;
		c->p[2] = (now.a + now.b / (w > 0.13f ? w : 0.13f)) * c->p[3];
	}
	return 1;
}
static u32 piece4(Corner *c, float (*p)[3], const float *u, const float *v, float part, float seed, float seen, float side, float light)
{
	static const BYTE order[6] = { 0, 1, 2, 0, 2, 3 };
	Corner q[4];
	u32 i;
	if (!(light > 0)) {
		float a[3], b[3], n[3];
		for (i = 0; i < 3; i++)
			a[i] = p[2][i] - p[0][i], b[i] = p[3][i] - p[1][i];
		n[0] = a[1] * b[2] - a[2] * b[1]; n[1] = a[2] * b[0] - a[0] * b[2]; n[2] = a[0] * b[1] - a[1] * b[0];
		n[1] = n[1] < 0 ? -n[1] : n[1];
		light = lightOn(n);
	}
	for (i = 0; i < 4; i++)
		if (!drawnAt(q + i, p[i], u[i], v[i], part, seed, light, seen, side))
			return 0;
	for (i = 0; i < 6; i++)
		c[i] = q[order[i]];
	return 6;
}
/* line: the points; wide, high: half of what it measures there; from, to: At.y at its ends */
static u32 tube(Corner *c, float (*line)[3], const float *wide, const float *high, u32 n, float size, float part, float seed, float seen, float from, float to)
{
	static const BYTE order[6] = { 0, 1, 2, 0, 2, 3 };
	static float ring[TRAIL][AROUND6 + 1][3], bright[TRAIL][AROUND6 + 1];
	Corner w[4];
	u32 i, j, k, m = 0, good;
	for (i = 0; i < n; i++) {
		const float *a = line[i ? i - 1 : 0], *b = line[i + 1 < n ? i + 1 : i];
		float f[3], s[3], u[3];
		for (k = 0; k < 3; k++)
			f[k] = a[k] - b[k];
		if (!unit(f))
			f[0] = 1, f[1] = f[2] = 0;
		s[0] = f[2]; s[1] = 0; s[2] = -f[0];
		if (!unit(s))
			s[0] = 1, s[2] = 0;
		cross(f, s, u);
		if (u[1] < 0)
			u[0] = -u[0], u[1] = -u[1], u[2] = -u[2];
		for (j = 0; j <= AROUND6; j++) {
			float g = (float)j / AROUND6 * 6.2831853f, up = cosine(g), out = sine(g), to3[3];
			for (k = 0; k < 3; k++) {
				ring[i][j][k] = line[i][k] + (s[k] * out * wide[i] + u[k] * up * high[i]) * size;
				to3[k] = s[k] * out * high[i] + u[k] * up * wide[i];
			}
			bright[i][j] = lightOn(to3);
		}
	}
	for (i = 0; i + 1 < n; i++)
		for (j = 0; j < AROUND6; j++) {
			for (good = 1, k = 0; k < 4; k++) {
				u32 a = i + (k == 1 || k == 2), d = j + (k >= 2);
				if (!drawnAt(w + k, ring[a][d], (float)d / AROUND6, from + (to - from) * (float)a / (float)(n - 1), part, seed, bright[a][d], seen, 0))
					good = 0;
			}
			for (k = 0; k < 6 && good; k++)
				c[m++] = w[order[k]];
		}
	return m;
}
/* a thin thing from one place to another, turned to the viewer */
static u32 stick(Corner *c, const float *a, const float *b, float r, float part, float seed, float seen, float side, float light)
{
	static const float ends[4] = { 0, 1, 1, 0 }, sides[4] = { 0, 0, 1, 1 };
	float q[4][3], d[3], e[3], x[3];
	u32 i;
	for (i = 0; i < 3; i++)
		d[i] = b[i] - a[i], e[i] = a[i] - eye.at[i];
	cross(d, e, x);
	if (!unit(x))
		return 0;
	for (i = 0; i < 3; i++) {
		q[0][i] = a[i] - x[i] * r; q[1][i] = b[i] - x[i] * r * 0.7f; q[2][i] = b[i] + x[i] * r * 0.7f; q[3][i] = a[i] + x[i] * r;
	}
	return piece4(c, q, ends, sides, part, seed, seen, side, light);
}
static u32 shade(Corner *c, float x, float y, float z, float yaw, float pitch, float along_, float aside, float seed, float seen)
{
	static const float ends[4] = { 0, 1, 1, 0 }, sides[4] = { 0, 0, 1, 1 };
	float q[4][3];
	u32 i;
	for (i = 0; i < 4; i++) {
		float a = (i == 0 || i == 3 ? -1.0f : 1.0f) * along_, d = (i < 2 ? -1.0f : 1.0f) * aside;
		q[i][0] = x + sine(yaw) * a + cosine(yaw) * d; q[i][1] = y + pitch * a; q[i][2] = z + cosine(yaw) * a - sine(yaw) * d;
	}
	return piece4(c, q, ends, sides, 4, seed, seen, 0, 1);
}

static u32 beastDrawn(Corner *c, const Beast *b, int kind, const float *n, float shown)
{
	static const float ends[4] = { 0, 1, 1, 0 }, sides[4] = { 0, 0, 1, 1 };
	float line[TRAIL][3], wide[TRAIL], high[TRAIL], q[4][3], f[3], sd[3], e[3], k, seen = shown * b->in, size = n[S_SIZE] / 100 * (kind == SNAKE ? 1 : 0.85f + 0.3f * (float)part1(b->seed * 7.13f)), x, y, a;
	u32 i, j, m = 0, many;
	int side;
	if (b->mode == GONE || b->mode == WAITS)
		return 0;
	for (k = 0, i = 0; i < 3; i++) {
		e[i] = b->at[i] - eye.at[i];
		k += e[i] * e[i];
	}
	k = root(k) * 2 - 0.5f;
	seen *= k < 0 ? 0 : k > 1 ? 1 : k;
	waterTop = -1e9f;
	k = along(e, eye.f);
	if (k > 0.1f) {
		x = along(e, eye.r) / now.x / k; y = along(e, eye.u) / now.y / k;
		if (x > -1 && x < 1 && y > -1 && y < 1 && seen > 0.02f) { /* for the log */
			x = size / now.x / k * 0.5f * (float)screenW;
			birdSeen.n++;
			birdSeen.large = birdSeen.large > x ? birdSeen.large : x;
		}
	}
	x = sine(b->yaw); y = cosine(b->yaw);
	f[0] = x; f[1] = b->pitch; f[2] = y;
	unit(f);
	sd[0] = y; sd[1] = 0; sd[2] = -x;
	if (kind == FISH) {
		static const float s[9] = { 0, 0.05f, 0.14f, 0.27f, 0.41f, 0.55f, 0.67f, 0.77f, 0.83f }, w[9] = { 0.006f, 0.03f, 0.047f, 0.055f, 0.052f, 0.04f, 0.026f, 0.014f, 0.008f },
			h[9] = { 0.01f, 0.048f, 0.082f, 0.108f, 0.112f, 0.09f, 0.058f, 0.034f, 0.03f };
		float up[3], tip[3];
		waterTop = crestAt(b->at[0], b->at[2], b->ground);
		for (j = 0; j < 2; j++) /* rings on the water where it went out or in */
			if (b->ring[j][3] > 0) {
				k = b->ring[j][3] / 1.6f;
				a = 0.12f + 0.75f * k;
				for (i = 0; i < 4; i++) {
					q[i][0] = b->ring[j][0] + (i == 0 || i == 3 ? -a : a); q[i][1] = b->ring[j][1] + 0.05f; q[i][2] = b->ring[j][2] + (i < 2 ? -a : a);
				}
				m += piece4(c + m, q, ends, sides, 5, b->seed, shown * (1 - k), k, 1);
			}
		if (seen < 0.02f || along(e, eye.f) < 0.1f) {
			waterTop = -1e9f;
			return m;
		}
		if (b->at[1] < b->ground) { /* the deeper and the flatter one looks, the less is seen */
			k = -e[1] / (root(along(e, e)) + 1e-3f) * 2.6f;
			seen *= (k < 0.15f ? 0.15f : k > 1 ? 1 : k) * (1 - 0.55f * (b->ground - b->at[1] > 1 ? 1 : b->ground - b->at[1]));
		}
		for (a = 0, i = 0; i < 9; i++) { /* it bends more towards the tail */
			k = 0.02f + s[i] * s[i] * 0.16f;
			k = k * sine(b->beat - s[i] * 5.5f) * (0.5f + (b->speed > 1.5f ? 1.5f : b->speed) * 0.5f) - b->bend * s[i] * s[i] * 0.22f;
			for (j = 0; j < 3; j++)
				line[i][j] = b->at[j] + (f[j] * (0.42f - s[i]) + sd[j] * k) * size;
			wide[i] = w[i]; high[i] = h[i];
		}
		m += tube(c + m, line, wide, high, 9, size, 1, b->seed, seen, 0, 1);
		cross(sd, f, up);
		if (up[1] < 0)
			up[0] = -up[0], up[1] = -up[1], up[2] = -up[2];
		k = 0.16f * sine(b->beat - 5.8f) * (0.6f + b->speed * 0.4f);
		for (i = 0; i < 3; i++) /* the fin at the end swings the furthest */
			tip[i] = line[8][i] + (-f[i] * 0.19f + sd[i] * k) * size;
		for (i = 0; i < 3; i++) {
			q[0][i] = line[8][i] + up[i] * 0.03f * size; q[1][i] = tip[i] + up[i] * 0.125f * size; q[2][i] = tip[i] - up[i] * 0.125f * size; q[3][i] = line[8][i] - up[i] * 0.03f * size;
		}
		m += piece4(c + m, q, ends, sides, 2, b->seed, seen, 0, 0);
		for (i = 0; i < 3; i++) { /* on the back */
			q[0][i] = line[3][i] + up[i] * 0.09f * size; q[1][i] = line[6][i] + up[i] * 0.045f * size; q[2][i] = line[5][i] + (up[i] * 0.15f - f[i] * 0.05f) * size; q[3][i] = line[4][i] + up[i] * 0.185f * size;
		}
		m += piece4(c + m, q, ends, sides, 0, b->seed, seen, 0, 0);
		for (side = -1; side <= 1; side += 2) {
			k = 0.5f + 0.3f * sine(b->beat * 0.37f);
			for (i = 0; i < 3; i++) {
				float o = sd[i] * (float)side;
				q[0][i] = line[2][i] + (o * 0.044f - up[i] * 0.03f) * size; q[1][i] = line[2][i] + (o * 0.13f * k + o * 0.05f - f[i] * 0.09f - up[i] * 0.075f) * size;
				q[2][i] = line[2][i] + (o * 0.1f * k + o * 0.05f - f[i] * 0.13f - up[i] * 0.05f) * size; q[3][i] = line[3][i] + (o * 0.05f - up[i] * 0.035f) * size;
			}
			m += piece4(c + m, q, ends, sides, 0, b->seed, seen, (float)side, 0);
		}
		waterTop = -1e9f;
		return m;
	}
	if (seen < 0.02f || along(e, eye.f) < -1)
		return 0;
	if (kind == SNAKE) {
		float gap = size / (TRAIL - 2), full = n[S_SIZE] / 100 / (TRAIL - 2);
		many = 22;
		for (i = 0; i < many; i++) {
			float s = (float)i / (float)(many - 1), r, way = s * size;
			const float *p0, *p1;
			s *= s * 0.4f + 0.6f; /* more points at the head */
			way = s * size;
			if (way <= b->went) {
				p0 = b->at; p1 = b->trail[0]; k = b->went > 1e-4f ? way / b->went : 0;
			} else {
				k = (way - b->went) / full;
				j = (u32)k;
				j = j > TRAIL - 2 ? TRAIL - 2 : j;
				k -= (float)j;
				k = k > 1 ? 1 : k;
				p0 = b->trail[j]; p1 = b->trail[j + 1];
			}
			for (j = 0; j < 3; j++)
				line[i][j] = p0[j] + (p1[j] - p0[j]) * k;
			r = s < 0.012f ? 0.006f : s < 0.05f ? 0.0165f : s < 0.075f ? 0.0125f : 0.0135f + 0.0085f * (s < 0.4f ? (s - 0.075f) / 0.325f : 1 - (s - 0.4f) / 0.6f * 2.35f);
			r = r < 0.002f ? 0.002f : r;
			wide[i] = s < 0.055f ? r * 1.25f : r;
			high[i] = s < 0.055f ? r * 0.8f : r * 0.92f;
			line[i][1] += r * size;
			if (s < 0.2f) { /* the front is held up, and drawn back */
				k = (1 - s / 0.2f);
				line[i][1] += (0.006f + 0.15f * b->up * k * (2 - k) * 0.8f) * k * size;
				for (j = 0; j < 3; j += 2)
					line[i][j] += (j ? cosine(b->yaw + b->look) : sine(b->yaw + b->look)) * (b->up * 0.05f * (k > 0.7f ? k - 0.7f : 0) * 3 - b->up * 0.07f * k) * size;
			}
		}
		(void)gap;
		for (i = 0; i + 2 < many; i += 2) { /* the shadow, a soft band below */
			float sx[2][2];
			for (j = 0; j < 2; j++) {
				const float *g = line[i + 2 * j], *g2 = line[i + 2 * j + 1 < many ? i + 2 * j + 1 : many - 1];
				float dx = g2[2] - g[2], dz = g[0] - g2[0], l = root(dx * dx + dz * dz) + 1e-5f;
				sx[j][0] = dx / l * 0.045f * size; sx[j][1] = dz / l * 0.045f * size;
			}
			for (j = 0; j < 4; j++) {
				u32 w = j == 1 || j == 2;
				const float *g = line[i + 2 * w];
				k = j >= 2 ? 1.0f : -1.0f;
				q[j][0] = g[0] + sx[w][0] * k; q[j][2] = g[2] + sx[w][1] * k;
				q[j][1] = b->at[1] + (g[1] - b->at[1] < 0 || i > 6 ? g[1] - b->at[1] - high[i] * size : 0) + 0.008f;
			}
			{
				static const float half[4] = { 0.5f, 0.5f, 0.5f, 0.5f };
				m += piece4(c + m, q, half, sides, 4, b->seed, seen, 0, 1);
			}
		}
		m += tube(c + m, line, wide, high, many, size, 1, b->seed, seen, 0, 1);
		k = sine(b->beat * 1.0f);
		if (b->up > 0.3f || (k > 0.2f && b->speed < 0.05f)) { /* the tongue */
			for (i = 0; i < 3; i++)
				q[0][i] = line[0][i], q[1][i] = line[0][i] + (line[0][i] - line[1][i]) * 1.0f;
			a = 0.03f + 0.012f * sine(b->beat * 9);
			q[1][0] = q[0][0] + sine(b->yaw + b->look) * a * size; q[1][1] = q[0][1] + 0.008f * sine(b->beat * 17) * size; q[1][2] = q[0][2] + cosine(b->yaw + b->look) * a * size;
			m += stick(c + m, q[0], q[1], 0.0018f * size + 0.0008f, 2, b->seed, seen, 0, 1);
		}
		return m;
	}
	/* a lizard */
	{
		static const float s[13] = { 0, 0.025f, 0.07f, 0.115f, 0.155f, 0.22f, 0.3f, 0.38f, 0.45f, 0.56f, 0.7f, 0.85f, 1 }, w[13] = { 0.006f, 0.022f, 0.036f, 0.034f, 0.025f, 0.04f, 0.048f, 0.043f, 0.028f, 0.02f, 0.013f, 0.007f, 0.002f },
			h[13] = { 0.006f, 0.013f, 0.021f, 0.021f, 0.018f, 0.024f, 0.027f, 0.025f, 0.021f, 0.017f, 0.011f, 0.006f, 0.002f }, yy[13] = { 0.035f, 0.037f, 0.042f, 0.042f, 0.036f, 0.036f, 0.035f, 0.034f, 0.031f, 0.022f, 0.014f, 0.008f, 0.004f };
		float middle = 0.32f, wave = 0.035f * (b->speed > 0.6f ? 1 : b->speed / 0.6f), rise = b->up * 0.35f * (0.5f + 0.5f * sine(b->t * 9));
		many = 13;
		a = 0.12f * size;
		m += shade(c + m, b->at[0] + x * a * 0.2f, b->at[1] + 0.01f, b->at[2] + y * a * 0.2f, b->yaw, b->pitch, size * 0.33f, size * 0.08f, b->seed, seen);
		for (i = 0; i < many; i++) {
			float ahead = middle - s[i], off, up = yy[i];
			off = -b->bend * ahead * (ahead < 0 ? -ahead : ahead) * 1.6f + wave * sine(b->beat - s[i] * 9);
			if (s[i] < 0.2f)
				off += b->look * (0.2f - s[i]) * 0.8f;
			if (ahead > 0) { /* sits up: its front goes up and back */
				up += rise * ahead * 0.95f;
				ahead *= 1 - 0.35f * rise;
			}
			for (j = 0; j < 3; j++)
				line[i][j] = b->at[j] + (f[j] * ahead + sd[j] * off + (j == 1 ? up : 0)) * size;
			wide[i] = w[i]; high[i] = h[i];
		}
		m += tube(c + m, line, wide, high, many, size, 1, b->seed, seen, 0, 1);
		for (i = 0; i < 4; i++) { /* the legs: across from each other they go together */
			u32 at = i < 2 ? 5 : 8;
			float hip[3], knee[3], foot[3], o = i & 1 ? 1.0f : -1.0f, t = b->beat + (i == 0 || i == 3 ? 0 : 3.14159265f), go = b->speed > 0.4f ? 1 : b->speed / 0.4f, lift = cosine(t) > 0 ? cosine(t) * go : 0, swing = sine(t) * go, r = 0.0075f;
			for (j = 0; j < 3; j++) {
				float up = j == 1 ? 1.0f : 0, bx = f[j] * (middle - s[at]), base = b->at[j];
				hip[j] = line[at][j] + sd[j] * o * wide[at] * 0.7f * size - up * high[at] * 0.4f * size;
				foot[j] = base + (bx + f[j] * ((i < 2 ? 0.045f : -0.01f) + swing * 0.055f) + sd[j] * o * 0.105f + up * (0.004f + lift * 0.02f)) * size;
				knee[j] = hip[j] + (sd[j] * o * 0.055f + f[j] * ((i < 2 ? -0.005f : 0.02f) + swing * 0.02f) + up * 0.016f) * size;
			}
			m += stick(c + m, hip, knee, r * size * 1.5f, 3, b->seed, seen, o, 0.8f);
			m += stick(c + m, knee, foot, r * size, 3, b->seed, seen, o, 0.8f);
			for (j = 0; j < 3; j++) /* the foot itself */
				hip[j] = foot[j] + (f[j] * 0.028f + sd[j] * o * 0.012f) * size;
			m += stick(c + m, foot, hip, r * size * 1.3f, 3, b->seed, seen, o, 0.8f);
		}
	}
	return m;
}

static const char *const kindName[] = { "", "birds", "fish", "", "lizards", "snakes" };
static u32 beastsDrawn(Corner *c, u32 s, float (*home)[3], u32 h, float dt, float shown)
{
	const float *n = swarm[s].n;
	int kind = (int)(n[S_BIRDS] + 0.5f);
	u32 i, j, k, m = 0, all = n[S_COUNT] > BIRD_MOST ? BIRD_MOST : (u32)n[S_COUNT], each = n[S_FLOCK] >= 1 ? (u32)n[S_FLOCK] : 1, groups;
	float d, sorts = n[S_SORTS] >= 1 ? n[S_SORTS] : 1;
	groups = (all + each - 1) / each;
	if (groups > FLOCKS) {
		groups = FLOCKS;
		each = (all + FLOCKS - 1) / FLOCKS;
	}
	heroesOn(home, h, dt);
	if (kind == FISH) {
		pondWanted = 120; /* pictures */
		if (!clearWay)
			findWay();
	} else if (groundKnown != 1)
		return 0;
	for (i = 0; i < groups; i++) {
		u32 first = i * each, end = first + each > all ? all : first + each, gone = 0, stands = 0;
		float *spot = flock[s][i].spot, low, y;
		for (j = first; j < end; j++) {
			gone += beasts[s][j].mode == GONE;
			stands += beasts[s][j].mode == STANDS;
		}
		flock[s][i].t -= dt;
		if (gone == end - first) {
			if (flock[s][i].there) {
				flock[s][i].there = 0;
				flock[s][i].t = n[S_AWAY] * (0.6f + 0.8f * chance());
			}
			k = i % h;
			if (away2(home[k], home[0]) > 64)
				k = 0;
			if (flock[s][i].t > 0 || !(dt > 0) || !findHome(s, i, kind, n, home[k], heroGoing[k], heroLow, flock[s][i].fresh)) {
				static u32 tried;
				if (!(flock[s][i].t > 0) && ++tried >= 1200 && tried % 1200 == 0 && tried < 12000)
					say("%s: %u places tried: %u without %s, %u too low or high, %u behind something, %u not level, %u in view", kindName[kind], tried, noPlace[0], kind == FISH ? "enough water" : "ground", noPlace[1], noPlace[2], noPlace[4], noPlace[5]);
				continue;
			}
			flock[s][i].there = 1;
			flock[s][i].told = 0;
			flock[s][i].t = n[S_STAY] * (0.6f + 0.8f * chance());
			flock[s][i].seed = (float)(u32)(chance() * sorts);
			for (j = first; j < end; j++) {
				Beast *b = &beasts[s][j];
				memset(b, 0, sizeof *b);
				memcpy(b->at, spot, 12);
				memcpy(b->den, spot, 12);
				b->seed = (flock[s][i].seed + 0.02f + 0.96f * chance()) / sorts;
				b->yaw = b->face = b->home = turned(chance() * 6.2831853f);
				b->mode = WAITS;
				b->lost = -1;
				b->t = 0.05f;
				if (j > first) {
					float a = chance() * 6.2831853f, r = kind == FISH ? 0.3f + 0.9f * chance() : 0.5f + 1.2f * chance();
					float x = spot[0] + sine(a) * r, z = spot[2] + cosine(a) * r;
					if (kind == FISH ? swims(x, z, &y, &low) : groundAt(x, z, spot[1], 0.5f, 0.5f, &y) && !hitsAt(spot[0], spot[1] + 0.2f, spot[2], x, y + 0.2f, z))
						b->at[0] = x, b->at[1] = y, b->at[2] = z;
				}
				b->ground = b->at[1];
				if (kind == FISH) {
					b->deep = n[S_LOW] + (n[S_HIGH] - n[S_LOW]) * chance();
					if (swims(b->at[0], b->at[2], &y, &low)) {
						b->ground = y;
						b->home = low;
					}
					b->at[1] = b->ground - b->deep < b->home ? b->home : b->ground - b->deep;
				}
				for (k = 0; k < TRAIL; k++) { /* a snake lies in its bends from the start */
					float w = (float)k / (TRAIL - 2), a = 0.75f * sine(-w * 6.2831853f * 2.1f), g = n[S_SIZE] / 100 / (TRAIL - 2);
					const float *p = k ? b->trail[k - 1] : b->at;
					b->trail[k][0] = p[0] - sine(b->yaw + a) * g; b->trail[k][2] = p[2] - cosine(b->yaw + a) * g;
					if (kind != SNAKE || (k & 3) || !groundAt(b->trail[k][0], b->trail[k][2], p[1], 0.2f, 0.3f, &b->trail[k][1]))
						b->trail[k][1] = p[1];
				}
				if (flock[s][i].fresh)
					b->in = 1;
			}
			flock[s][i].fresh = 0;
			if (!swarm[s].told) {
				swarm[s].told = 1;
				say("%s: %s, %u of them, %d cm from the hero", kindName[kind], swarm[s].title, end - first, (int)(root(away2(spot, home[0])) * 100));
			}
		}
		if (stands && !flock[s][i].told) {
			static u32 lines;
			flock[s][i].told = 1;
			if (lines++ < 15)
				say("%s: %u of %s are there, %d cm from the hero and %d cm higher", kindName[kind], stands, swarm[s].title, (int)(root(away2(spot, home[0])) * 100), (int)((spot[1] - home[0][1]) * 100));
		}
		if (kind == FISH && flock[s][i].there && dt > 0 && (flock[s][i].from[2] -= dt) < 0) { /* they swim on together */
			float a = chance() * 6.2831853f, r = 1.5f + 4 * chance(), x = spot[0] + sine(a) * r, z = spot[2] + cosine(a) * r;
			flock[s][i].from[2] = 0.3f;
			d = root((x - home[0][0]) * (x - home[0][0]) + (z - home[0][2]) * (z - home[0][2]));
			if (d < n[S_RADIUS] && d > n[S_SHY] && swims(x, z, &y, &low) && swims((x + spot[0]) / 2, (z + spot[2]) / 2, &d, &low)) {
				spot[0] = x; spot[1] = y; spot[2] = z;
				flock[s][i].from[2] = 3 + 5 * chance();
			}
		}
		d = root(away2(spot, home[0]));
		if (d > n[S_RADIUS] + 10 && (spot[0] - eye.at[0]) * eye.f[0] + (spot[2] - eye.at[2]) * eye.f[2] < 0) { /* left behind, and nobody looks */
			for (j = first; j < end; j++)
				beasts[s][j].mode = GONE;
			flock[s][i].there = 0;
			flock[s][i].t = 0.3f;
			continue;
		}
		for (j = first; j < end; j++) {
			Beast *b = &beasts[s][j];
			Bird *b2 = &birds[s][j];
			float close = 1e9f, *who = home[0], size = n[S_SIZE] / 100;
			b2->mode = GONE;
			if (b->mode == GONE)
				continue;
			for (k = 0; k < h; k++) { /* who runs is feared more */
				float up = home[k][1] - b->at[1];
				d = root(away2(home[k], b->at)) - n[S_SHY] * (0.55f + 0.16f * heroFast[k]);
				if (d < close && up < 3.5f && up > -3) {
					close = d;
					who = home[k];
				}
			}
			if (dt > 0) {
				if (b->mode == WAITS) {
					if ((b->t -= dt) > 0)
						continue;
					b->mode = STANDS;
					b->t = chance();
				}
				if (b->mode == STANDS && (close < 0 || (flock[s][i].t < 0 && !b->jumps))) {
					b->mode = LEAVES;
					b->t = 0;
					b->up = 0;
					b->turn = 0;
					b->go = n[S_SPEED] * (kind == LIZARD ? 3.0f : 0.95f);
					d = towards(b->at[0] - who[0], b->at[2] - who[2]);
					if (kind == LIZARD)
						turnTo(b, d + (chance() - 0.5f) * 0.8f, 0.4f);
					else if (kind == SNAKE)
						b->home = turned(turned(d));
				}
				if (kind != FISH && (b->peek -= dt) < 0) {
					b->peek = 0.2f + 0.1f * chance();
					d = isSeen(b->at) || (kind == SNAKE && (isSeen(b->trail[TRAIL / 2]) || isSeen(b->trail[TRAIL - 3])));
					b->seen = d > 0 && away2(b->at, eye.at) < 12 * 12;
					if (!(d > 0)) /* nobody looks: there is no need to come or go slowly, and to be half there when somebody turns round */
						b->in = b->fades ? 0 : 1;
				}
				if (b->mode == LEAVES && kind != FISH) { /* It runs until nobody sees it, or until it feels safe. Nobody vanishes before the eyes of the viewer. */
					b->t += dt;
					if (b->fades) {
						b->in -= dt * (kind == SNAKE ? 1.5f : 3);
						if (b->in <= 0) {
							b->mode = GONE;
							continue;
						}
					} else if (b->t > (kind == SNAKE ? 6 : 1.1f) && !b->seen && (close > 2 || b->t > 9 || flock[s][i].t < 0))
						b->fades = 1; /* into a hole */
					else if (b->t > (kind == SNAKE ? 6 : 1.1f) && close > 1.6f && (flock[s][i].t >= 0 || b->t > 20)) {
						b->mode = STANDS;
						b->go = 0;
						b->t = 0.4f + chance();
						b->stuck = 0;
						memcpy(b->den, b->at, 12);
						memcpy(spot, b->at, 12);
						if (flock[s][i].t < 0)
							flock[s][i].t = 15;
					}
				} else if (b->mode == LEAVES) {
					b->t += dt;
					if (kind == FISH && close > 2.5f && b->t > 1.2f && flock[s][i].t > 0) { /* they come together again */
						b->mode = STANDS;
						b->t = 0;
					} else if (b->t > (kind == SNAKE ? 6 : 1.1f) && (close > 2 || b->t > 9 || flock[s][i].t < 0)) { /* into a hole */
						b->in -= dt * (kind == SNAKE || kind == FISH ? 0.8f : 3);
						if (b->in <= 0) {
							b->mode = GONE;
							continue;
						}
					}
				}
				if (!b->fades && (b->mode == STANDS || b->t < 1 || kind != FISH))
					b->in = b->in + dt * 1.5f > 1 ? 1 : b->in + dt * 1.5f;
				b->lay = near1(b->lay, 1, dt * 6);
				if (kind == LIZARD)
					lizardOn(b, n, b->den, dt);
				else if (kind == SNAKE) {
					b->beat += dt * 2;
					snakeOn(b, n, b->den, who, close, dt);
				} else
					fishOn(b, s, first, end, n, spot, who, dt);
				if (kind == LIZARD)
					walkOn(b, size, dt);
			}
			if (b->mode == WAITS)
				continue;
			if (kind != FISH) { /* for the question where the ground that is seen is */
				b2->mode = STANDS;
				if (kind == SNAKE) { /* below its head, and at its end */
					memcpy(b2->at, b->at, 12);
					memcpy(b2->from, b->trail[TRAIL - 3], 12);
				} else {
					float x = sine(b->yaw) * size * 0.28f, z = cosine(b->yaw) * size * 0.28f, up = b->pitch * size * 0.28f;
					b2->at[0] = b->at[0] + x; b2->at[1] = b->at[1] + up; b2->at[2] = b->at[2] + z;
					b2->from[0] = b->at[0] - x; b2->from[1] = b->at[1] - up; b2->from[2] = b->at[2] - z;
				}
				memcpy(tilt.from, b2->at, 12);
				tilt.way[0] = b2->from[0] - b2->at[0]; tilt.way[2] = b2->from[2] - b2->at[2];
				d = tilt.way[0] * tilt.way[0] + tilt.way[2] * tilt.way[2];
				d = d > 0.01f * size * size ? 1 / d : 0;
				tilt.way[0] *= d; tilt.way[2] *= d;
				tilt.on = 1;
				b2->at[1] += 0.27f * size;
				b2->hop = 0;
			}
			birdSlot = (float)j + (kind == FISH ? 0 : 0.98f * b->lay);
			nearer = kind == FISH ? 0 : depthTex && !groundBroken ? 1 : 2.5f; /* more, when the ground that is seen is not known */
			m += beastDrawn(c + m, b, kind, n, shown);
			nearer = 0;
			tilt.on = 0;
		}
	}
	birdsCount(kindName[kind]);
	return m;
}
