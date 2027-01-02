/* Places on plants where an insect can sit. The leaves, flowers and grass that
   the game draws are known by their pictures, for the wind. Once in a while a few
   points are taken from what is drawn: where a triangle is, and where its
   picture is not see-through. */
#define PERCHES 96
typedef struct { float at[3], n[3]; int low, taken; } Perch;
static Perch perch[PERCHES];
static u32 perchN, perchNext, perchFrame; /* perchFrame: the picture in which they are looked for */
static DWORD readWay(DWORD usage);

/* how much is there at a point of a picture: 0 to 255, or -1 if it cannot be told */
static int coverAt(IDirect3DBaseTexture9 *any, float u, float v)
{
	IDirect3DTexture9 *t = (IDirect3DTexture9 *)any;
	D3DSURFACE_DESC s;
	D3DLOCKED_RECT r;
	UINT level = 0, levels, x, y, bit;
	int is = -1;
	if (!t || IDirect3DTexture9_GetType(t) != D3DRTYPE_TEXTURE)
		return -1;
	for (levels = IDirect3DTexture9_GetLevelCount(t);; level++) { /* a small one tells enough */
		if (FAILED(IDirect3DTexture9_GetLevelDesc(t, level, &s)))
			return -1;
		if ((s.Width <= 128 && s.Height <= 128) || level + 1 >= levels)
			break;
	}
	if (s.Pool == D3DPOOL_DEFAULT || (s.Format != D3DFMT_DXT1 && s.Format != D3DFMT_DXT2 && s.Format != D3DFMT_DXT3 && s.Format != D3DFMT_DXT4 && s.Format != D3DFMT_DXT5 && s.Format != D3DFMT_A8R8G8B8))
		return -1;
	u -= (float)(int)u; v -= (float)(int)v; /* a picture goes on beyond its edges */
	u = u < 0 ? u + 1 : u; v = v < 0 ? v + 1 : v;
	x = (UINT)(u * (float)s.Width); y = (UINT)(v * (float)s.Height);
	if (x >= s.Width || y >= s.Height || FAILED(IDirect3DTexture9_LockRect(t, level, &r, NULL, D3DLOCK_READONLY)))
		return -1;
	bit = (y & 3) * 4 + (x & 3);
	if (s.Format == D3DFMT_A8R8G8B8)
		is = ((const unsigned char *)r.pBits)[y * r.Pitch + 4 * x + 3];
	else {
		const unsigned char *b = (const unsigned char *)r.pBits + y / 4 * r.Pitch + x / 4 * (s.Format == D3DFMT_DXT1 ? 8 : 16);
		if (s.Format == D3DFMT_DXT1)
			is = (b[0] | b[1] << 8) <= (b[2] | b[3] << 8) && (b[4 + bit / 4] >> (bit % 4 * 2) & 3) == 3 ? 0 : 255;
		else if (s.Format == D3DFMT_DXT2 || s.Format == D3DFMT_DXT3)
			is = (b[bit / 2] >> (bit % 2 * 4) & 15) * 17;
		else {
			unsigned long long all = 0;
			int k;
			for (k = 7; k >= 2; k--)
				all = all << 8 | b[k];
			k = (int)(all >> (3 * bit)) & 7;
			is = k == 0 ? b[0] : k == 1 ? b[1] : b[0] > b[1] ? ((8 - k) * b[0] + (k - 1) * b[1]) / 7 : k == 6 ? 0 : k == 7 ? 255 : ((6 - k) * b[0] + (k - 1) * b[1]) / 5;
		}
	}
	IDirect3DTexture9_UnlockRect(t, level);
	return is;
}

/* from a corner, as the thing has it, to its place in the world, by way of the screen */
static void toWorld(const float *m, const float *p, float *to)
{
	float x = (along(m, p) + m[3]) * now.x, y = (along(m + 4, p) + m[7]) * now.y, w = along(m + 12, p) + m[15];
	int k;
	for (k = 0; k < 3; k++)
		to[k] = eye.at[k] + eye.r[k] * x + eye.u[k] * y + eye.f[k] * w;
}

/* The corners of a thing that is being drawn, to look at. */
typedef struct { IDirect3DVertexBuffer9 *vb; IDirect3DIndexBuffer9 *ib; void *lv, *lx; UINT at, z, all, place, map, kind; int wide, skin; } Mesh;
static void meshShut(Mesh *h)
{
	if (h->lx) IDirect3DIndexBuffer9_Unlock(h->ib);
	if (h->ib) IDirect3DIndexBuffer9_Release(h->ib);
	if (h->lv) IDirect3DVertexBuffer9_Unlock(h->vb);
	if (h->vb) IDirect3DVertexBuffer9_Release(h->vb);
}
static int meshOpen(IDirect3DDevice9 *d, const Drawn *g, Mesh *h) /* call meshShut in any case */
{
	IDirect3DVertexDeclaration9 *decl = NULL;
	D3DVERTEXELEMENT9 el[MAXD3DDECLLENGTH + 1];
	D3DVERTEXBUFFER_DESC vd;
	D3DINDEXBUFFER_DESC id;
	UINT i, n = 0;
	memset(h, 0, sizeof *h);
	h->place = h->map = 0xffff;
	if ((g->t != D3DPT_TRIANGLELIST && g->t != D3DPT_TRIANGLESTRIP) || !g->n || FAILED(IDirect3DDevice9_GetVertexDeclaration(d, &decl)) || !decl)
		return 0;
	if (FAILED(IDirect3DVertexDeclaration9_GetDeclaration(decl, NULL, &n)) || n > sizeof el / sizeof el[0] || FAILED(IDirect3DVertexDeclaration9_GetDeclaration(decl, el, &n)))
		n = 0;
	IDirect3DVertexDeclaration9_Release(decl);
	for (i = 0; i < n && el[i].Stream != 0xff; i++) {
		h->skin |= el[i].Usage == D3DDECLUSAGE_BLENDWEIGHT || el[i].Usage == D3DDECLUSAGE_BLENDINDICES;
		if (el[i].Stream || el[i].UsageIndex)
			continue;
		if (el[i].Usage == D3DDECLUSAGE_POSITION && el[i].Type == D3DDECLTYPE_FLOAT3)
			h->place = el[i].Offset;
		if (el[i].Usage == D3DDECLUSAGE_TEXCOORD && (el[i].Type == D3DDECLTYPE_FLOAT2 || el[i].Type == D3DDECLTYPE_SHORT2)) {
			h->map = el[i].Offset;
			h->kind = el[i].Type;
		}
	}
	if (h->place == 0xffff || FAILED(IDirect3DDevice9_GetStreamSource(d, 0, &h->vb, &h->at, &h->z)) || !h->vb || h->place + 12 > h->z || (h->map != 0xffff && h->map + (h->kind == D3DDECLTYPE_SHORT2 ? 4 : 8) > h->z) || FAILED(IDirect3DVertexBuffer9_GetDesc(h->vb, &vd)) ||
	    FAILED(IDirect3DVertexBuffer9_Lock(h->vb, 0, 0, &h->lv, readWay(vd.Usage))) || !h->lv)
		return 0;
	h->all = (vd.Size - (h->at < vd.Size ? h->at : vd.Size)) / h->z;
	if (!g->indexed)
		return 1;
	if (FAILED(IDirect3DDevice9_GetIndices(d, &h->ib)) || !h->ib || FAILED(IDirect3DIndexBuffer9_GetDesc(h->ib, &id)) || FAILED(IDirect3DIndexBuffer9_Lock(h->ib, 0, 0, &h->lx, readWay(id.Usage))) || !h->lx)
		return 0;
	h->wide = id.Format == D3DFMT_INDEX32;
	return (g->a + (g->t == D3DPT_TRIANGLELIST ? 3 * g->n : g->n + 2)) * (h->wide ? 4 : 2) <= id.Size;
}
static const char *meshAt(const Mesh *h, const Drawn *g, UINT i, UINT q) /* corner q of triangle i */
{
	UINT o = g->a + (g->t == D3DPT_TRIANGLELIST ? i * 3 + q : i + q);
	INT c = h->lx ? (INT)(h->wide ? ((const u32 *)h->lx)[o] : ((const WORD *)h->lx)[o]) + g->b : (INT)o;
	return c < 0 || (UINT)c >= h->all ? NULL : (const char *)h->lv + h->at + (UINT)c * h->z;
}
static float across(float w[3][3], float *n) /* which way a triangle faces, and how large it is, twice */
{
	float e[2][3];
	int k;
	for (k = 0; k < 3; k++) {
		e[0][k] = w[1][k] - w[0][k];
		e[1][k] = w[2][k] - w[0][k];
	}
	n[0] = e[0][1] * e[1][2] - e[0][2] * e[1][1]; n[1] = e[0][2] * e[1][0] - e[0][0] * e[1][2]; n[2] = e[0][0] * e[1][1] - e[0][1] * e[1][0];
	return root(along(n, n));
}

/* Leaves that have fallen lie flat on the ground, as one picture of many of them,
   and no wind takes them. What is known of a thing is kept, and looked at again
   after a while, as another area may have something else at the same place. */
static struct { u32 vb, index, a, n, when; int b, flat; } flats[1024];
static int liesFlat(IDirect3DDevice9 *d, const Drawn *g)
{
	u32 h = (leafStream * 7 + leafIndex * 31 + g->a * 17 + g->n + (u32)g->b * 5) * 2654435761u >> 22, i, q, step;
	float w[3][3], n[3], l, all = 0, flat = 0;
	Mesh x;
	if (flats[h].when && flats[h].vb == leafStream && flats[h].index == leafIndex && flats[h].a == g->a && flats[h].n == g->n && flats[h].b == g->b && frames - flats[h].when < 900 + (h & 255))
		return flats[h].flat;
	lookEye();
	if (!eye.ok || !(now.x > 0))
		return 0;
	flats[h].vb = leafStream; flats[h].index = leafIndex; flats[h].a = g->a; flats[h].n = g->n; flats[h].b = g->b;
	flats[h].when = frames ? frames : 1;
	flats[h].flat = 0;
	if (meshOpen(d, g, &x))
		for (step = g->n / 48 + 1, i = 0; i < g->n; i += step) {
			const char *p = NULL;
			for (q = 0; q < 3 && (p = meshAt(&x, g, i, q)) != NULL; q++)
				toWorld(now.m, (const float *)(p + x.place), w[q]);
			if (!p) {
				all = 0;
				break;
			}
			if (!((l = across(w, n)) > 1e-7f))
				continue;
			all += l;
			if (n[1] > 0.7f * l || n[1] < -0.7f * l)
				flat += l;
		}
	meshShut(&x);
	flats[h].flat = all > 0 && flat > 0.9f * all;
	if (flats[h].flat) {
		static u32 lines;
		static void *last;
		if (last != leafUnder && lines++ < 20) {
			char name[64];
			last = leafUnder;
			nameOf(leafUnder, name, sizeof name);
			say("wind: %s lies on the ground here, so it keeps still", name);
		}
	}
	return flats[h].flat;
}

/* takes some places from a plant that is being drawn */
static void perchDraw(IDirect3DDevice9 *d, const Drawn *g, u32 leaf)
{
	Mesh h;
	UINT i, q;
	int tries, still = liesFlat(d, g);
	lookEye();
	if (!eye.ok || !(now.x > 0))
		return;
	if (!meshOpen(d, g, &h))
		goto end;
	for (tries = 0; tries < 10; tries++) {
		const char *p[3];
		float w[3][3], a = root(chance()), b = chance(), part[3] = { 1 - a, a * (1 - b), a * b }, is[3], n1[3], u = 0, v = 0, l;
		int k;
		i = (UINT)(chance() * (float)g->n);
		if (i >= g->n)
			i = g->n - 1;
		for (q = 0; q < 3; q++) {
			if (!(p[q] = meshAt(&h, g, i, q)))
				goto end;
			toWorld(now.m, (const float *)(p[q] + h.place), w[q]);
			if (h.map != 0xffff && h.kind == D3DDECLTYPE_SHORT2) {
				u += part[q] * (float)((const short *)(p[q] + h.map))[0] / 2048; v += part[q] * (float)((const short *)(p[q] + h.map))[1] / 2048;
			} else if (h.map != 0xffff) {
				u += part[q] * ((const float *)(p[q] + h.map))[0]; v += part[q] * ((const float *)(p[q] + h.map))[1];
			}
		}
		for (k = 0; k < 3; k++)
			is[k] = part[0] * w[0][k] + part[1] * w[1][k] + part[2] * w[2][k];
		l = across(w, n1);
		for (a = 0, k = 0; k < 3; k++)
			a += (is[k] - eye.at[k]) * (is[k] - eye.at[k]);
		if (!(l > 1e-5f) || !(a < 400) || (h.map != 0xffff && u > -500 && u < 500 && v > -500 && v < 500 && (k = coverAt(leafUnder, u, v)) >= 0 && k < 160))
			continue;
		/* a leaf that lies: its upper side. One that stands: the side that is seen */
		b = n1[1] / l;
		b = b > 0.5f ? 1 : b < -0.5f ? -1 : (eye.at[0] - is[0]) * n1[0] + (eye.at[1] - is[1]) * n1[1] + (eye.at[2] - is[2]) * n1[2] < 0 ? -1 : 1;
		for (k = 0; k < 3; k++) {
			perch[perchNext].at[k] = is[k];
			perch[perchNext].n[k] = n1[k] * b / l;
		}
		perch[perchNext].low = still ? 2 : leaf == LOW; /* what lies still has no wind, see perchWind */
		perch[perchNext].taken = 0;
		perchNext = (perchNext + 1) % PERCHES;
		perchN = perchN < PERCHES ? perchN + 1 : PERCHES;
		break;
	}
end:
	meshShut(&h);
}

/* where the wind has a point of a plant now: the same as in withWind */
static void perchWind(const float *at, int low, float *by)
{
	static const float quick[] = { 0.31f, 1.23f };
	float way[2], w[3], s[2], less = low ? 0.3f : 1;
	int i, k;
	by[0] = by[1] = by[2] = 0;
	if (low == 2 || !windN || off || (int)(frames - breeze.frame) > 60 || !(breeze.force > 0))
		return;
	way[0] = sine(windAt[4] * 0.0174533f); way[1] = sine(windAt[4] * 0.0174533f + 1.5707963f);
	for (i = 0; i < 2; i++) {
		double p = breeze.t * quick[i];
		w[0] = i ? 1.31f : way[0] * 0.15f; w[1] = i ? 0.77f : 0.03f; w[2] = i ? -1.07f : way[1] * 0.15f;
		for (k = 0; k < 3; k++)
			p -= (double)at[k] * w[k];
		s[i] = 2 * (float)part1(p) - 1;
		s[i] = 4 * s[i] * (1 - (s[i] < 0 ? -s[i] : s[i]));
	}
	s[0] *= 0.07f * less * breeze.force * breeze.gust;
	s[1] *= 0.024f * (low ? 0.5f : 1) * breeze.force * windAt[2] * (0.4f + 0.6f * breeze.gust);
	by[0] = way[0] * s[0] + way[1] * 0.6f * s[1];
	by[1] = -0.12f * s[0] + s[1];
	by[2] = way[1] * s[0] - way[0] * 0.6f * s[1];
}
