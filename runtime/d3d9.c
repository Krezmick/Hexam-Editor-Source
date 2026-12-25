/* Hexam Editor runtime: a d3d9.dll beside Sudeki.exe. It passes everything on
   to the real Direct3D 9 of Windows and does two things on the way:

   - textures: the first time the game uses a texture, its pixels are turned
     into a key. If SudekiMods\runtime\textures.idx knows the key, the DDS file
     named there is used instead, in any size.
   - effects: before a picture is shown, the pixel shaders listed in
     SudekiMods\runtime\effects.txt are run over it. They are read again
     whenever that file changes, also while the game runs. F9 turns them off
     and on.
   - depth: effects that ask for it get the distance of every pixel. For that
     the game's depth buffer is made as a texture (INTZ), which works without
     anti-aliasing only. These effects run when the 3D scene is complete and
     before the flat pictures of the menus are drawn over it.
   - crashes: when the game stops with an error, crash.txt says where, with the
     level, the calls that led there and the modules.
   - debugging: with a file debug.txt here, keys reach what the game's makers
     left in the program: F5 free camera, F6 note the place in the log, F7 speed,
     F8 pause, F11 wireframe.

   It needs no C runtime, changes nothing in the game's memory and writes only
   log.txt and seen.bin in its own folder.

   Build: i686-w64-mingw32-gcc -O2 -fno-builtin -nostdlib -shared -o d3d9.dll \
          d3d9.c d3d9.def -lkernel32 -luser32 -Wl,--enable-stdcall-fixup,-e,_DllMain@12 -s */

#define COBJMACROS
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <tlhelp32.h>
#include <d3d9.h>
#include <d3dcommon.h>

#define API __declspec(dllexport)
typedef unsigned int u32;

// ------------------------------------------------------------- helpers
void *memset(void *d, int c, size_t n) { char *p = d; while (n--) *p++ = (char)c; return d; }
void *memcpy(void *d, const void *s, size_t n) { char *p = d; const char *q = s; while (n--) *p++ = *q++; return d; }
static void *get(SIZE_T n) { return HeapAlloc(GetProcessHeap(), HEAP_ZERO_MEMORY, n); }
static void drop(void *p) { if (p) HeapFree(GetProcessHeap(), 0, p); }

static char dir[MAX_PATH + 64]; /* ...\SudekiMods\runtime\ */
static HANDLE logFile = INVALID_HANDLE_VALUE, seenFile = INVALID_HANDLE_VALUE;
static CRITICAL_SECTION cs;

static void path(char *out, const char *name) { lstrcpynA(out, dir, MAX_PATH); lstrcatA(out, name); }

static void say(const char *f, ...)
{
	char b[1100];
	DWORD n;
	va_list a;
	if (logFile == INVALID_HANDLE_VALUE)
		return;
	va_start(a, f);
	wvsprintfA(b, f, a); //1024 characters max
	va_end(a);
	lstrcatA(b, "\r\n");
	WriteFile(logFile, b, lstrlenA(b), &n, NULL);
}

static char *readAll(const char *name, DWORD *size)
{
	char p[MAX_PATH * 2], *b = NULL;
	DWORD n = 0, got = 0;
	HANDLE h;
	path(p, name);
	h = CreateFileA(p, GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, NULL, OPEN_EXISTING, 0, NULL);
	if (h == INVALID_HANDLE_VALUE)
		return NULL;
	n = GetFileSize(h, NULL);
	if (n != INVALID_FILE_SIZE && n < 256u << 20 && (b = get(n + 1)) != NULL && (!ReadFile(h, b, n, &got, NULL) || got != n)) {
		drop(b);
		b = NULL;
	}
	CloseHandle(h);
	if (b && size)
		*size = n;
	return b;
}

// ------------------------------------------------------------ textures
typedef struct { u32 a, b, size, id; } Known; /* key, width | height << 16, file */
static Known *known;
static u32 knownN, replaced;

/* Parts of the skies, from sky.idx; id is what it is. Rays start at them.
   The same file has the shine maps of armour and weapons. */
enum { SKY_NONE, SKY_PART, SKY_STAR, SKY_SUN, SKY_MOON, SKY_GLOW, SHINE };
 /* a glow is a sun whose picture other things use too */
static Known *sky;
static u32 skyN;

/* One slot for each texture address. A new texture at the address clears it. */
typedef struct { void *tex; IDirect3DTexture9 *repl; DWORD next; u32 tries, sky; } Slot;
#define SLOTS 65536
static Slot slots[SLOTS];
static u32 used;

static Slot *slotOf(void *t, int make)
{
	u32 i = ((u32)(UINT_PTR)t >> 3) * 2654435761u >> 16;
	while (slots[i].tex && slots[i].tex != t)
		i = (i + 1) & (SLOTS - 1);
	if (!slots[i].tex) {
		if (!make || used > SLOTS / 2)
			return NULL;
		used++;
		slots[i].tex = t;
	}
	return &slots[i];
}

static void forget(void *t)
{
	Slot *s;
	EnterCriticalSection(&cs);
	if ((s = slotOf(t, 0)) != NULL) {
		s->repl = NULL;
		s->tries = s->sky = 0;
	}
	LeaveCriticalSection(&cs);
}

static int rowsOf(D3DFORMAT f, u32 w, u32 h, u32 *bytes, u32 *rows)
{
	switch ((u32)f) {
	case D3DFMT_DXT1: *bytes = (w + 3) / 4 * 8; *rows = (h + 3) / 4; return 1;
	case D3DFMT_DXT3: case D3DFMT_DXT5: *bytes = (w + 3) / 4 * 16; *rows = (h + 3) / 4; return 1;
	case D3DFMT_A8R8G8B8: case D3DFMT_X8R8G8B8: *bytes = w * 4; *rows = h; return 2;
	}
	return 0;
}

/* The same sum is made in texkey.go from the game's files. */
static int keyOf(IDirect3DTexture9 *t, u32 *a, u32 *b, D3DSURFACE_DESC *d)
{
	D3DLOCKED_RECT l;
	u32 bytes, rows, x, y, or, h1 = 2166136261u, h2 = 0;
	int kind;
	if (FAILED(IDirect3DTexture9_GetLevelDesc(t, 0, d)) || d->Pool != D3DPOOL_MANAGED || (kind = rowsOf(d->Format, d->Width, d->Height, &bytes, &rows)) == 0)
		return 0;
	if (FAILED(IDirect3DTexture9_LockRect(t, 0, &l, NULL, D3DLOCK_READONLY | D3DLOCK_NO_DIRTY_UPDATE)))
		return 0;
	or = kind == 2 ? 0xff000000u : 0;
	for (y = 0; y < rows; y++) {
		const u32 *p = (const u32 *)((const char *)l.pBits + (INT_PTR)y * l.Pitch);
		for (x = 0; x < bytes / 4; x++) {
			u32 v = p[x] | or;
			h1 = (h1 ^ v) * 16777619u;
			h2 = (h2 + v) * 2654435761u;
			h2 ^= h2 >> 15;
		}
	}
	IDirect3DTexture9_UnlockRect(t, 0);
	*a = h1;
	*b = h2;
	return 1;
}

static IDirect3DTexture9 *loadDDS(IDirect3DDevice9 *dev, u32 id)
{
	char name[64];
	DWORD n = 0;
	u32 *h, w, ht, mips, i, o = 128;
	char *b;
	D3DFORMAT f;
	IDirect3DTexture9 *t = NULL;
	wsprintfA(name, "textures\\%08x.dds", id);
	b = readAll(name, &n);
	if (!b) {
		say("%s cannot be read", name);
		return NULL;
	}
	h = (u32 *)b;
	if (n < 128 || h[0] != 0x20534444) {
		say("%s is not a DDS file", name);
		drop(b);
		return NULL;
	}
	ht = h[3]; w = h[4]; mips = h[7] ? h[7] : 1;
	f = h[20] & 4 ? (D3DFORMAT)h[21] : D3DFMT_A8R8G8B8;
	if (!w || !ht || w > 8192 || ht > 8192 || mips > 14 || !rowsOf(f, w, ht, &i, &i) || FAILED(IDirect3DDevice9_CreateTexture(dev, w, ht, mips, 0, f, D3DPOOL_MANAGED, &t, NULL))) {
		say("%s, %u by %u, could not be made into a texture", name, w, ht);
		drop(b);
		return NULL;
	}
	for (i = 0; i < mips; i++) {
		D3DLOCKED_RECT l;
		u32 ww = w >> i ? w >> i : 1, hh = ht >> i ? ht >> i : 1, bytes, rows, y;
		rowsOf(f, ww, hh, &bytes, &rows);
		if (bytes * rows > n - o || FAILED(IDirect3DTexture9_LockRect(t, i, &l, NULL, 0))) {
			say("%s is incomplete", name);
			IDirect3DTexture9_Release(t);
			drop(b);
			return NULL;
		}
		for (y = 0; y < rows; y++)
			memcpy((char *)l.pBits + (INT_PTR)y * l.Pitch, b + o + y * bytes, bytes);
		IDirect3DTexture9_UnlockRect(t, i);
		o += bytes * rows;
	}
	drop(b);
	return t;
}

static const GUID mine = { 0x7c1d2f5e, 0x3b0a, 0x4e6c, { 0x9a, 0x51, 0x48, 0x45, 0x58, 0x41, 0x4d, 0x31 } };

static IDirect3DBaseTexture9 *swap(IDirect3DDevice9 *dev, IDirect3DBaseTexture9 *b, u32 *part)
{
	IDirect3DTexture9 *t = (IDirect3DTexture9 *)b, *r;
	D3DSURFACE_DESC d;
	Slot *s;
	u32 k[4], i;
	DWORD now, n;
	EnterCriticalSection(&cs);
	s = slotOf(b, 1);
	if (!s || s->repl || s->tries >= 3) {
		r = s ? s->repl : NULL;
		goto end;
	}
	r = NULL;
	now = GetTickCount();
	if (s->tries && (int)(now - s->next) < 0)
		goto end;
	s->next = now + 1000; /* once more later: another thread may still be filling it */
	s->tries++;
	if (IDirect3DBaseTexture9_GetType(b) != D3DRTYPE_TEXTURE || !keyOf(t, &k[0], &k[1], &d)) {
		s->tries = 3;
		goto end;
	}
	k[2] = d.Width | d.Height << 16;
	k[3] = d.Format;
	if (seenFile != INVALID_HANDLE_VALUE)
		WriteFile(seenFile, k, 16, &n, NULL);
	for (i = 0; i < skyN; i++)
		if (sky[i].a == k[0] && sky[i].b == k[1] && sky[i].size == k[2])
			s->sky = sky[i].id;
	for (i = 0; i < knownN; i++)
		if (known[i].a == k[0] && known[i].b == k[1] && known[i].size == k[2]) {
			s->tries = 3;
			r = loadDDS(dev, known[i].id);
			if (r) {
				say("texture %08x replaced", known[i].id);
				replaced++;
				/* the game's texture keeps the new one alive, and takes it along */
				if (FAILED(IDirect3DTexture9_SetPrivateData(t, &mine, r, sizeof(IUnknown *), D3DSPD_IUNKNOWN))) {
					IDirect3DTexture9_Release(r);
					r = NULL;
				} else
					IDirect3DTexture9_Release(r);
				s->repl = r;
			}
			break;
		}
end:
	*part = s ? s->sky : SKY_NONE;
	LeaveCriticalSection(&cs);
	return r ? (IDirect3DBaseTexture9 *)r : b;
}

/* --------------------------------------------------------------- depth */
#define INTZ ((D3DFORMAT)MAKEFOURCC('I', 'N', 'T', 'Z'))
typedef struct { void **vt; void *real; LONG refs; void *parent; } Stand;

static Stand *depthStand;             /* what the game holds as its depth buffer */
static IDirect3DTexture9 *depthTex;   /* the same, to read from */
static D3DFORMAT depthAsked;
static UINT screenW, screenH;
static int wantDepth;                 /* an effect needed it when the game started */
static int multisampled;

/* The scene of the picture that is being drawn. The game keeps the matrix from
   an object to the screen in the constants 3 to 6 of all its vertex shaders.
   Its last row is 0 0 0 1 for flat things, and the distance for others. */
static struct {
	float m[16];
	int flat, rhw, onBack, inScene, done;
	u32 deep, gap, last, before;      /* 3D draws, changes from 3D to flat, kind of the last draw, 3D draws of the picture before */
	float a, b, x, y;                 /* depth = a + b / distance; size of the view at distance 1 */
	int votes, sized;                 /* sized: how many agree on x and y */
	float up[3], nextUp[3];           /* upwards in the world, as the camera sees it: right, up, forward */
	int upVotes, upKnown;
} now = { .flat = 1, .onBack = 1 };
#define GAPS 32
static u32 atGap[GAPS];
static u32 useGap = GAPS;             /* where the menus began in the picture before */

/* How long each picture takes. One that takes much longer than those before is
   what one sees as a stutter, and the log says what was going on in it. */
static struct {
	double each, usual, sea[2];       /* length of a tick in ms; the usual time; with water in view and without */
	LONGLONG last;
	double ours, waits;               /* time in this layer, and until Windows took the picture */
	u32 scenes, textures, shaders, said, saidAt, n[2], slow, round;
} pace;
static LONGLONG ticks(void)
{
	LARGE_INTEGER t;
	return QueryPerformanceCounter(&t) ? t.QuadPart : 0;
}
static void paceAdd(LONGLONG since) { pace.ours += (double)(ticks() - since) * pace.each; }

static u32 lightN;                   /* effects that ask where the light comes from */
static void eyeVote(const float *m, float ww);
static float root(float v)
{
	__asm__("fsqrt" : "+t"(v));
	return v;
}

/* Things in the world stand upright, so their own upward direction is that of
   the world. Those that do not are fewer. The one most agree on counts. */
static void upwards(const float *m, const float *w, float lw)
{
	float x = m[0] * m[0] + m[1] * m[1] + m[2] * m[2], y = m[4] * m[4] + m[5] * m[5] + m[6] * m[6], u[3], l;
	if (!(x > 1e-12f && y > 1e-12f))
		return;
	u[0] = m[1] / root(x); u[1] = m[5] / root(y); u[2] = w[1] / lw;
	l = u[0] * u[0] + u[1] * u[1] + u[2] * u[2];
	if (!(l > 0.98f && l < 1.02f)) /* stretched differently in height and width */
		return;
	l = u[0] * now.nextUp[0] + u[1] * now.nextUp[1] + u[2] * now.nextUp[2];
	if (now.upVotes && l > 0.9998f) {
		now.upVotes++;
		return;
	}
	if (now.upVotes && --now.upVotes)
		return;
	memcpy(now.nextUp, u, sizeof u);
	now.upVotes = 1;
}

static void camera(void)
{
	const float *m = now.m, *z = m + 8, *w = m + 12;
	float ww = w[0] * w[0] + w[1] * w[1] + w[2] * w[2], a, b, x, y, mm, nn, o, q;
	if (!(ww > 1e-12f))
		return;
	upwards(m, w, root(ww));
	if (lightN)
		eyeVote(m, ww);
	a = (z[0] * w[0] + z[1] * w[1] + z[2] * w[2]) / ww;
	b = z[3] - a * w[3];
	if (!(now.votes && a - now.a < 1e-5f && now.a - a < 1e-5f)) {
		if ((now.votes && --now.votes) || !(b < 0)) /* the camera most things are drawn with counts */
			return;
		now.a = a; now.b = b;
		now.votes = 1;
		now.sized = 0;
	} else
		now.votes++;
	/* How much is in view. A thing that is longer one way would give a wrong
	   answer, and its rows are then not at right angles. Of the others, what
	   most of them say counts, and not what comes first: another view draws
	   other things first, and the sun would be looked for beside its place. */
	mm = m[0] * m[0] + m[1] * m[1] + m[2] * m[2];
	nn = m[4] * m[4] + m[5] * m[5] + m[6] * m[6];
	x = mm / ww; y = nn / ww;
	if (!(x > 1e-6f && y > 1e-6f))
		return;
	o = m[0] * w[0] + m[1] * w[1] + m[2] * w[2]; q = m[4] * w[0] + m[5] * w[1] + m[6] * w[2];
	if (o * o > 1e-6f * mm * ww || q * q > 1e-6f * nn * ww) {
		if (now.x > 0)
			return;
	} else {
		o = x * now.x * now.x - 1; q = y * now.y * now.y - 1; /* 0 when it says the same */
		if (now.sized && o < 1e-3f && o > -1e-3f && q < 1e-3f && q > -1e-3f) {
			now.sized++;
			return;
		}
		if (now.sized && --now.sized)
			return;
		now.sized = 1;
	}
	now.x = 1 / root(x); now.y = 1 / root(y);
}

/* ------------------------------------------------------------- effects */
#define MAXFX 16
typedef HRESULT(WINAPI *Compile)(LPCSTR, UINT, const void *, void *, LPCSTR, LPCSTR, DWORD, ID3DBlob **, ID3DBlob **, void **);
typedef struct { IDirect3DPixelShader9 *first, *main; int depth, light, shine, wide; } Fx;
static Fx fx[MAXFX];
static u32 fxN, sceneN, shineN;
static IDirect3DVertexShader9 *vs;
#define FINDERS 9
static IDirect3DPixelShader9 *finders[FINDERS]; /* see findCode */
static IDirect3DTexture9 *copy, *work, *light;
#define WIDE 8
static IDirect3DTexture9 *wide[WIDE]; /* half size, a quarter and so on, for soft light, see spread */
static UINT wideW[WIDE], wideH[WIDE];
static u32 wideN;
static int wideBroken;
static IDirect3DPixelShader9 *spreader[2];
#define MASK 256
#define STEPS 8 /* 128 64 32 16 8 4 2 1 */
static IDirect3DTexture9 *mask[2], *small[STEPS]; /* the sun and the moon alone; halves for their middle */
static u32 skyAt[4], inMask[2], skyDraw, skySeen, skyFirst, skyWas, maskBroken; /* draws are counted; first of this picture and of the one before */
static D3DSURFACE_DESC copyDesc;
static FILETIME fxTime;
static DWORD fxLook, frames, started;
static int off, keyDown, broken, lit;

/* Where the lights are in the world, and not only in the picture: 0 the sun,
   1 the moon, 2 the brightest sky. The search for light finds a place in one
   picture. The camera of the game says which way that is, and from then on the
   place is worked out for every picture, also when the light is hidden, cut by
   the edge, or behind the viewer. So it does not wander over the sky. */
static struct { int known, other, sure, look; float way[3], next[3], bright, much; } lamp[3]; /* much: how much light there was when it was in full view */
static struct { float r[3], u[3], f[3], at[3]; u32 frame; int ok, side, seen, not, trust; } eye;
static IDirect3DTexture9 *spot;
#define TELLS 18
static IDirect3DQuery9 *tells[TELLS]; /* 4 for each of the first four places of spot, and 2 for the last */
static u32 told_;                     /* which of them are on their way, a bit for each */
static struct { float r[3], u[3], f[3], x, y; u32 frame, asked, tries; int had[5]; } search;
static int spotBroken;
static HMODULE exe;
static void *inGame(const char *name);
static int peek(const void *a, void *out, SIZE_T n);

//Water
static IDirect3DPixelShader9 *water, *flatten;
static IDirect3DTexture9 *deep;       /* how far away everything behind the water is */
static IDirect3DTexture9 *air;        /* two pixels, the colour of the whole picture and of its sky, changing slowly */
static IDirect3DPixelShader9 *airMix;
static int airKnown;
typedef struct { int indexed; D3DPRIMITIVETYPE t; INT b; UINT m, v, a, n; } Drawn;
static struct Lake { void *vb; INT b; UINT a; u32 seen; float raw[4], tint[4]; } lakes[64];
#define POURED 512
static struct { void *vb; UINT at; u32 set; Drawn g; float m[16]; } poured[POURED]; /* the pieces of water in this picture */
static u32 pouredN, pouredIn;
static u32 streams;                   /* how often the game has said where points come from */
static int waterFresh, waterBroken;   /* the picture behind the water was taken */
static int waterOver;                 /* the shader adds to the water of the game, and does not take its place */
static IDirect3DPixelShader9 *waterOld[8];
static struct { IDirect3DVertexShader9 *old; int tint; } waterVs[64];
static IDirect3DVertexShader9 *surface;
static u32 waterVsN;
static IDirect3DVertexShader9 *setVs;
static IDirect3DVertexShader9 *placedVs[32], *shifted; /* those that get places on the screen, and the one that moves such things */
static u32 placedVsN;
static IDirect3DPixelShader9 *setPs;
static int hudOn;                     /* the display in the game has another size, or a key */
#define BUSY (sceneN || water || hudOn)

/* Armour and weapons. What the makers of the game wanted to shine has a map
   that says how much. A thing that is drawn with one is drawn once more, into
   a picture of its own that takes the shine and the distance. The distance comes
   from a copy of the game's vertex shader that passes its place on as well. */
static IDirect3DTexture9 *metal;
static IDirect3DPixelShader9 *shiner[4]; /* for each stage the map can be at */
static int shineAt[4], metalFresh, metalBroken;
static struct { IDirect3DVertexShader9 *old, *with; } shineVs[512];
static u32 shineVsN;

static DWORD *compile(const char *src, u32 n, const char *entry, const char *profile, const char *name, ID3DBlob **code)
{
	static Compile f;
	ID3DBlob *err = NULL;
	HRESULT r;
	u32 i = 0;
	int loops = 0;
	*code = NULL;
	if (!f) {
		HMODULE m = LoadLibraryA("d3dx9_30.dll"); /* the Steam version needs it too, others have another one */
		char other[16];
		int v = 43;
		for (; !m && v >= 24; v--) {
			wsprintfA(other, "d3dx9_%u.dll", v);
			m = LoadLibraryA(other);
		}
		f = m ? (Compile)(void *)GetProcAddress(m, "D3DXCompileShader") : NULL;
		if (!f) {
			say("effect error: there is no d3dx9 library with a shader compiler. Install the DirectX End-User Runtimes of Microsoft");
			return NULL;
		}
	}
	/* loops stay loops (D3DXSHADER_PREFER_FLOW_CONTROL): unrolled they are too long for some cards */
	for (; i + 4 < n && !loops; i++)
		loops = src[i] == 'f' && src[i + 1] == 'o' && src[i + 2] == 'r' && (src[i + 3] == '(' || src[i + 3] == ' ');
	r = f(src, n, NULL, NULL, entry, profile, loops ? 1 << 10 : 0, code, &err, NULL);
	if (FAILED(r) || !*code) {
		char b[900];
		lstrcpynA(b, err ? (const char *)err->lpVtbl->GetBufferPointer(err) : "unknown error", sizeof b);
		say("effect error in %s: %s", name, b);
		*code = NULL;
	}
	if (err)
		err->lpVtbl->Release(err);
	return *code ? (*code)->lpVtbl->GetBufferPointer(*code) : NULL;
}

static IDirect3DPixelShader9 *pixelShader(IDirect3DDevice9 *dev, const char *src, u32 n, const char *entry, const char *title)
{
	ID3DBlob *c;
	IDirect3DPixelShader9 *p = NULL;
	DWORD *code = compile(src, n, entry, "ps_3_0", title, &c);
	if (code) {
		if (FAILED(IDirect3DDevice9_CreatePixelShader(dev, code, &p))) {
			say("effect error in %s: the graphics card does not take it", title);
			p = NULL;
		}
		c->lpVtbl->Release(c);
	}
	return p;
}

static void noEffects(void)
{
	if (water)
		IDirect3DPixelShader9_Release(water);
	water = NULL;
	while (fxN) { /* these macros use what they are given twice */
		fxN--;
		IDirect3DPixelShader9_Release(fx[fxN].main);
		if (fx[fxN].first)
			IDirect3DPixelShader9_Release(fx[fxN].first);
	}
	sceneN = lightN = shineN = 0;
}

/* Where the light comes from. The sun and the moon are parts of the sky model
   with textures of their own. When the game draws one, it is drawn once more,
   alone, into a small picture. The middle of its light is the place. For skies
   that have neither, the brightest part of the sky is found the same way.
   0 and 1 weigh every pixel with its place, 2 halves until one pixel is left,
   3 divides, 4 writes a place that is known. 5 and 6 are for a sun that none of
   the textures gives away: something white in the sky, small and round. White
   clouds are neither as white nor as small, so what counts is how much of it
   there is and how far it is spread. 7 looks at one place: how much of it is
   open sky, and how white that is. 8 leaves so many places as one number of a
   result says, see tells. No loops: not every graphics card takes
   long ones. */
static const char *const findCode[FINDERS] = {
	"sampler S:register(s0);float4 main(float2 uv:TEXCOORD0):COLOR{float l=dot(tex2D(S,uv).rgb,float3(0.3,0.59,0.11));l*=l*l;return float4(uv*l,l,1);}",
	"sampler S:register(s0);sampler D:register(s1);float4 Cam:register(c2);float4 main(float2 uv:TEXCOORD0):COLOR{"
	"float z=Cam.y/min(tex2D(D,uv).r-Cam.x,-1e-7);float b=dot(tex2D(S,uv).rgb,float3(0.3,0.59,0.11));"
	"float l=b*step(Cam.y/(1-Cam.x)*0.8,z);l*=l;l*=l;return float4(uv*l,l,b*l);}",
	"sampler S:register(s0);float4 main(float2 uv:TEXCOORD0):COLOR{return tex2D(S,uv);}",
	"sampler S:register(s0);float4 K:register(c3);float4 main(float2 uv:TEXCOORD0):COLOR{float4 s=tex2D(S,uv);"
	"return float4(s.z>1e-6?s.xy/max(s.z,1e-6):float2(0.5,0.3),saturate(s.z*K.y),K.z>0.5?s.w/max(s.z,1e-6):K.x);}",
	"float4 K:register(c3);float4 main(float2 uv:TEXCOORD0):COLOR{return K;}",
	"sampler S:register(s0);sampler D:register(s1);float4 Z:register(c0);float4 Cam:register(c2);float4 main(float2 uv:TEXCOORD0):COLOR{"
	"float z=Cam.y/min(tex2D(D,uv).r-Cam.x,-1e-7);float3 c=saturate(tex2D(S,uv).rgb);float l=min(c.r,min(c.g,c.b))*step(Cam.y/(1-Cam.x)*0.8,z);"
	"l*=l;l*=l;l*=l;l*=l;float2 o=(uv-0.5)*float2(Z.x*Z.w,1);return float4(uv*l,l,dot(o,o)*l);}",
	"sampler S:register(s0);float4 Z:register(c0);float4 main(float2 uv:TEXCOORD0):COLOR{float4 s=tex2D(S,uv);float w=max(s.z,1e-6);"
	"float2 p=s.xy/w;float2 o=(p-0.5)*float2(Z.x*Z.w,1);float k=step(0.0005,s.z)*step(s.w/w-dot(o,o),0.0144);"
	"return float4(lerp(float2(0.5,0.3),p,k),saturate(s.z*200)*k,s.z);}",
	"sampler S:register(s0);sampler D:register(s1);float4 Z:register(c0);float4 Cam:register(c2);float4 K:register(c3);"
	"float2 A(float x,float y){float2 u=K.xy+float2(x*Z.y*Z.z,y)*0.012;float z=Cam.y/min(tex2D(D,u).r-Cam.x,-1e-7);float o=step(Cam.y/(1-Cam.x)*0.8,z);"
	"float3 c=saturate(tex2D(S,u).rgb);float l=min(c.r,min(c.g,c.b));l*=l;l*=l;l*=l;return float2(o,o*l);}"
	"float4 main(float2 uv:TEXCOORD0):COLOR{float2 s=A(0,0)+A(1,0)+A(-1,0)+A(0,1)+A(0,-1);return float4(s.x/5,s.y/max(s.x,0.01),0,1);}",
	"sampler S:register(s0);float4 K:register(c3);float4 main(float2 uv:TEXCOORD0):COLOR{float4 v=tex2Dlod(S,float4(K.x,0.5,0,0));"
	"float t=K.y<0.5?v.x:K.y<1.5?v.y:K.y<2.5?v.z:v.w;clip(sqrt(saturate(t))-(floor(uv.x*K.z)+floor(uv.y*K.z)*K.z+0.5)/(K.z*K.z));return 0;}",
};

/* Soft light. The first step of an effect is halved again and again, each time
   with thirteen looks at the picture before, so that no small light is missed or
   jumps from pixel to pixel. Then every size is laid over the next larger one,
   softened by nine looks. A few cheap steps reach as far as hundreds of looks
   would, and there are no gaps between them that could show. K is the size of a
   pixel of the picture that is read, and how much the smaller one counts. */
static const char *const spreadCode[2] = {
	"sampler S:register(s0);float4 K:register(c3);float4 T(float2 a){return tex2D(S,a);}float4 main(float2 u:TEXCOORD0):COLOR{float2 k=K.xy,m=float2(k.x,-k.y);"
	"float4 c=(T(u-k)+T(u+k)+T(u-m)+T(u+m))*0.125;"
	"c+=T(u)*0.125+(T(u-2*k)+T(u+2*k)+T(u-2*m)+T(u+2*m))*0.03125;"
	"float2 x=float2(2*k.x,0),y=float2(0,2*k.y);return c+(T(u-x)+T(u+x)+T(u-y)+T(u+y))*0.0625;}",
	"sampler S:register(s0);float4 K:register(c3);float4 T(float2 a){return tex2D(S,a);}float4 main(float2 u:TEXCOORD0):COLOR{float2 k=K.xy,m=float2(k.x,-k.y),x=float2(k.x,0),y=float2(0,k.y);"
	"float4 c=T(u)*0.25+(T(u-x)+T(u+x)+T(u-y)+T(u+y))*0.125+(T(u-k)+T(u+k)+T(u-m)+T(u+m))*0.0625;return float4(c.rgb,K.z);}",
};

static int makeSpreaders(IDirect3DDevice9 *dev)
{
	u32 i;
	for (i = 0; i < 2; i++)
		if (!spreader[i] && (spreader[i] = pixelShader(dev, spreadCode[i], lstrlenA(spreadCode[i]), "main", "soft light")) == NULL)
			return 0;
	return 1;
}

/* one line of effects.txt: file, title and what it uses, with tabs between */
static char *column(char **at)
{
	char *s = *at, *p = s;
	while (*p && *p != '\t')
		p++;
	*at = *p ? p + 1 : p;
	*p = 0;
	return s;
}

static int uses(const char *s, char c)
{
	while (*s && *s != c)
		s++;
	return *s == c;
}

static int makeShiner(IDirect3DDevice9 *dev)
{
	static const char src[] = "sampler S:register(s%u);float4 main(float2 uv:TEXCOORD%u,float4 p:TEXCOORD7):COLOR{"
		"float3 c=tex2D(S,uv).rgb;return float4(max(c.r,max(c.g,c.b)),p.w,0,1);}";
	char b[300];
	ID3DBlob *c;
	DWORD *code;
	u32 i;
	for (i = 0; i < 4; i++) {
		if (shiner[i])
			continue;
		wsprintfA(b, src, i, i);
		if ((code = compile(b, lstrlenA(b), "main", "ps_2_0", "the shine of armour", &c)) == NULL)
			return 0;
		if (FAILED(IDirect3DDevice9_CreatePixelShader(dev, code, &shiner[i])))
			shiner[i] = NULL;
		c->lpVtbl->Release(c);
		if (!shiner[i])
			return 0;
	}
	return 1;
}

static void loadEffects(IDirect3DDevice9 *dev)
{
	static const char vsrc[] = "void main(float4 p:POSITION,float2 t:TEXCOORD0,out float4 o:POSITION,out float2 u:TEXCOORD0){o=p;u=t;}";
	WIN32_FILE_ATTRIBUTE_DATA a;
	char p[MAX_PATH * 2], *list, *s;
	ID3DBlob *c;
	DWORD *code;
	path(p, "effects.txt");
	if (!GetFileAttributesExA(p, GetFileExInfoStandard, &a))
		memset(&a, 0, sizeof a);
	if (a.ftLastWriteTime.dwLowDateTime == fxTime.dwLowDateTime && a.ftLastWriteTime.dwHighDateTime == fxTime.dwHighDateTime)
		return;
	fxTime = a.ftLastWriteTime;
	noEffects();
	broken = 0;
	say("reading effects");
	list = readAll("effects.txt", NULL);
	if (!list)
		return;
	if (!vs && *list && (code = compile(vsrc, sizeof vsrc - 1, "main", "vs_3_0", "the vertex shader", &c)) != NULL) {
		if (FAILED(IDirect3DDevice9_CreateVertexShader(dev, code, &vs)))
			vs = NULL;
		c->lpVtbl->Release(c);
	}
	for (s = list; *s && fxN < MAXFX;) {
		char *line = s, *file, *title, *use, *src;
		Fx e;
		DWORD n;
		while (*s && *s != '\n' && *s != '\r')
			s++;
		while (*s == '\n' || *s == '\r')
			*s++ = 0;
		file = column(&line);
		title = column(&line);
		use = column(&line);
		if (!*file || !vs)
			continue;
		memset(&e, 0, sizeof e);
		e.depth = uses(use, 'd');
		e.light = uses(use, 'l');
		if (e.depth && !depthTex) {
			say(!wantDepth     ? "effect error in %s: start the game again. The first shader that needs the depth of the scene cannot be added while the game runs"
			    : multisampled ? "effect error in %s: it needs the depth of the scene, which cannot be read together with anti-aliasing. Turn anti-aliasing off in the game's options"
			                   : "effect error in %s: the depth of the scene cannot be read on this graphics card", title);
			continue;
		}
		if (e.light) {
			u32 i;
			for (i = 0; i < FINDERS && (finders[i] || (finders[i] = pixelShader(dev, findCode[i], lstrlenA(findCode[i]), "main", "the search for light")) != NULL); i++)
				;
			if (i < 5)
				continue;
		}
		e.shine = uses(use, 'm');
		if (uses(use, 'b') && makeSpreaders(dev)) { /* followed by how wide, 0 to 9 */
			const char *q = use;
			while (*q != 'b')
				q++;
			e.wide = 1 + (q[1] >= '0' && q[1] <= '9' ? q[1] - '0' : 5);
		}
		if (e.shine && !makeShiner(dev))
			continue;
		if ((src = readAll(file, &n)) == NULL) {
			say("effect error in %s: the file cannot be read", title);
			continue;
		}
		if (uses(use, 'w')) {
			static const char distance[] = "sampler D:register(s1);float4 Cam:register(c2);float4 main(float2 uv:TEXCOORD0):COLOR{return Cam.y/min(tex2D(D,uv).r-Cam.x,-1e-7);}";
			static const char place[] = "float4 X:register(c3);float4 Y:register(c4);float4 Z:register(c5);float4 W:register(c6);"
				"void main(float4 p:POSITION,float3 n:NORMAL,out float4 o:POSITION,out float4 at:TEXCOORD0,out float3 q:TEXCOORD1,out float3 up:TEXCOORD2)"
				"{float4 v=float4(p.xyz,1);o=float4(dot(v,X),dot(v,Y),dot(v,Z),dot(v,W));at=o;q=p.xyz;up=n;}";
			/* the whole picture; and of it the sky above the horizon, which stays as it was while none is in view.
			   Below it the sky has a colour of its own, that nobody is meant to see */
			static const char whole[] = "sampler S:register(s0);sampler D:register(s1);float4 K:register(c3);float4 U:register(c4);float4 main(float2 uv:TEXCOORD0):COLOR{float3 s=0;float4 h=0;"
				"for(int y=0;y<6;y++)for(int x=0;x<8;x++){float4 a=float4((x+0.5)/8,(y+0.5)/12,0,0);float3 c=tex2Dlod(S,a).rgb;s+=c;h+=float4(c,1)*step(K.y,tex2Dlod(D,a).r)*step(0.03,dot(float3(a.x*2-1,1-a.y*2,1),U.xyz));}"
				"s/=48;float on=step(0.5,uv.x)*step(1.5,h.a);return float4(lerp(s,h.rgb/max(h.a,1),on),lerp(K.z,K.x,max(step(uv.x,0.5),on)));}";
			if (!airMix)
				airMix = pixelShader(dev, whole, sizeof whole - 1, "main", "the colour of the picture");
			if (!flatten)
				flatten = pixelShader(dev, distance, sizeof distance - 1, "main", "the depth behind water");
			if (!surface && (code = compile(place, sizeof place - 1, "main", "vs_3_0", "the surface of water", &c)) != NULL) {
				if (FAILED(IDirect3DDevice9_CreateVertexShader(dev, code, &surface)))
					surface = NULL;
				c->lpVtbl->Release(c);
			}
			if (!water && flatten && surface && (water = pixelShader(dev, src, n, "main", title)) != NULL) {
				lightN += e.light;
				waterBroken = 0;
				waterOver = uses(use, 'o');
				say("effect ready: %s, %u letters", title, n);
			}
			drop(src);
			continue;
		}
		if (!uses(use, 'f') || (e.first = pixelShader(dev, src, n, "first", title)) != NULL) {
			if ((e.main = pixelShader(dev, src, n, "main", title)) != NULL) {
				fx[fxN++] = e;
				sceneN += e.depth;
				lightN += e.light;
				shineN += e.shine;
				say("effect ready: %s", title);
			} else if (e.first)
				IDirect3DPixelShader9_Release(e.first);
		}
		drop(src);
	}
	drop(list);
}

static void noTargets(void)
{
	u32 i;
	for (i = 0; i < 2; i++) {
		if (mask[i])
			IDirect3DTexture9_Release(mask[i]);
		mask[i] = NULL;
		inMask[i] = 0;
	}
	for (i = 0; i < STEPS; i++) {
		if (small[i])
			IDirect3DTexture9_Release(small[i]);
		small[i] = NULL;
	}
	for (i = 0; i < WIDE; i++) {
		if (wide[i])
			IDirect3DTexture9_Release(wide[i]);
		wide[i] = NULL;
	}
	wideN = 0;
	wideBroken = 0;
	maskBroken = 0;
	if (copy)
		IDirect3DTexture9_Release(copy);
	if (work)
		IDirect3DTexture9_Release(work);
	if (light)
		IDirect3DTexture9_Release(light);
	if (deep)
		IDirect3DTexture9_Release(deep);
	if (metal)
		IDirect3DTexture9_Release(metal);
	if (air)
		IDirect3DTexture9_Release(air);
	if (spot)
		IDirect3DTexture9_Release(spot);
	spot = NULL;
	for (i = 0; i < TELLS; i++) {
		if (tells[i])
			IDirect3DQuery9_Release(tells[i]);
		tells[i] = NULL;
	}
	told_ = 0;
	search.frame = 0;
	copy = work = light = deep = metal = air = NULL;
	airKnown = 0;
	memset(lakes, 0, sizeof lakes);
	metalFresh = metalBroken = 0;
	waterFresh = 0;
	lit = 0;
}

static void allGone(void)
{
	u32 i;
	noTargets();
	noEffects();
	waterVsN = placedVsN = 0;
	if (shifted)
		IDirect3DVertexShader9_Release(shifted);
	shifted = NULL;
	while (shineVsN) {
		shineVsN--;
		if (shineVs[shineVsN].with)
			IDirect3DVertexShader9_Release(shineVs[shineVsN].with);
	}
	for (i = 0; i < 2; i++) {
		if (spreader[i])
			IDirect3DPixelShader9_Release(spreader[i]);
		spreader[i] = NULL;
	}
	for (i = 0; i < 4; i++) {
		if (shiner[i])
			IDirect3DPixelShader9_Release(shiner[i]);
		shiner[i] = NULL;
	}
	if (surface)
		IDirect3DVertexShader9_Release(surface);
	surface = NULL;
	if (flatten)
		IDirect3DPixelShader9_Release(flatten);
	flatten = NULL;
	if (airMix)
		IDirect3DPixelShader9_Release(airMix);
	airMix = NULL;
	setVs = NULL;
	setPs = NULL;
	memset(waterOld, 0, sizeof waterOld);
	if (vs)
		IDirect3DVertexShader9_Release(vs);
	for (i = 0; i < FINDERS; i++) {
		if (finders[i])
			IDirect3DPixelShader9_Release(finders[i]);
		finders[i] = NULL;
	}
	vs = NULL;
	memset(&fxTime, 0, sizeof fxTime);
	EnterCriticalSection(&cs);
	memset(slots, 0, sizeof slots);
	used = 0;
	LeaveCriticalSection(&cs);
}

/* fills a surface through a pixel shader */
static void quadAt(IDirect3DDevice9 *d, IDirect3DSurface9 *to, const D3DVIEWPORT9 *v, IDirect3DPixelShader9 *p)
{
	float q[4][6];
	u32 i, w = v->Width, h = v->Height;
	IDirect3DDevice9_SetRenderTarget(d, 0, to);
	IDirect3DDevice9_SetViewport(d, v);
	for (i = 0; i < 4; i++) { /* moved by half a pixel, as Direct3D 9 wants it */
		q[i][0] = (i & 1 ? 1.0f : -1.0f) - 1.0f / (float)w;
		q[i][1] = (i & 2 ? -1.0f : 1.0f) + 1.0f / (float)h;
		q[i][2] = 0; q[i][3] = 1;
		q[i][4] = i & 1 ? 1.0f : 0; q[i][5] = i & 2 ? 1.0f : 0;
	}
	IDirect3DDevice9_SetPixelShader(d, p);
	IDirect3DDevice9_DrawPrimitiveUP(d, D3DPT_TRIANGLESTRIP, 2, q, sizeof q[0]);
}
static void quad(IDirect3DDevice9 *d, IDirect3DSurface9 *to, UINT w, UINT h, IDirect3DPixelShader9 *p)
{
	D3DVIEWPORT9 v = { 0, 0, w, h, 0, 1 };
	quadAt(d, to, &v, p);
}

static IDirect3DSurface9 *surfaceOf(IDirect3DTexture9 *t)
{
	IDirect3DSurface9 *s = NULL;
	return t && SUCCEEDED(IDirect3DTexture9_GetSurfaceLevel(t, 0, &s)) ? s : NULL;
}

static int makeSmall(IDirect3DDevice9 *d)
{
	u32 i, w = MASK / 2;
	for (i = 0; i < STEPS; i++, w /= 2)
		if (!small[i] && FAILED(IDirect3DDevice9_CreateTexture(d, w, w, 1, D3DUSAGE_RENDERTARGET, D3DFMT_A16B16G16R16F, D3DPOOL_DEFAULT, &small[i], NULL))) {
			small[i] = NULL;
			return 0;
		}
	return 1;
}

/* Fills one pixel of the light texture: 0 the sun, 1 the moon, 2 the brightest
   sky, 3 the sun by its look, which takes the place of the sun unless it is for
   a search. Sampler 0 is left empty. */
static void findOne(IDirect3DDevice9 *d, IDirect3DSurface9 *to, u32 which, IDirect3DTexture9 *from, int once)
{
	D3DVIEWPORT9 v = { which == 3 && !once ? 0 : which, 0, 1, 1, 0, 1 };
	float k[4] = { which == 2 && lit && !once ? 0.06f : 1, which == 2 ? 16 : 8000, (float)once, 0 };
	u32 i, w = MASK / 2;
	for (i = 0; i < STEPS; i++, w /= 2) {
		IDirect3DSurface9 *s = surfaceOf(small[i]);
		if (!s)
			return;
		IDirect3DDevice9_SetTexture(d, 0, (IDirect3DBaseTexture9 *)(i ? small[i - 1] : from));
		quad(d, s, w, w, finders[i ? 2 : which == 3 ? 5 : which == 2]);
		IDirect3DDevice9_SetTexture(d, 0, NULL);
		IDirect3DSurface9_Release(s);
	}
	IDirect3DDevice9_SetPixelShaderConstantF(d, 3, k, 1);
	IDirect3DDevice9_SetTexture(d, 0, (IDirect3DBaseTexture9 *)small[STEPS - 1]);
	IDirect3DDevice9_SetRenderState(d, D3DRS_ALPHABLENDENABLE, which == 2 && lit && !once); /* moves slowly, so that rays do not jump */
	quadAt(d, to, &v, finders[which == 3 ? 6 : 3]);
	IDirect3DDevice9_SetRenderState(d, D3DRS_ALPHABLENDENABLE, 0);
	IDirect3DDevice9_SetTexture(d, 0, NULL);
}

/* the camera of the game, once for each picture. This is asked for with every
   thing that is drawn, so nothing may come before the first line. */
static void lookEye(void)
{
	char *(__cdecl *man)(void);
	char *(__attribute__((thiscall)) *render)(void *);
	char *p;
	float w[15], l;
	int i, k;
	if (eye.frame == frames + 1)
		return;
	eye.frame = frames + 1;
	if (eye.seen > eye.not && eye.trust < 120)
		eye.trust++;
	if (eye.not > 3 + 2 * eye.seen && --eye.trust < 0) { /* the other side is the right one; a few things that are mirrored do not count, nor a view that is full of them */
		eye.trust = 0;
		eye.side = eye.side < 0 ? 1 : -1;
		memset(lamp, 0, sizeof lamp);
		search.frame = search.tries = 0;
	} else if (eye.seen && !eye.side)
		eye.side = 1;
	eye.ok = eye.seen = eye.not = 0;
	man = inGame("?GetCameraManager@@YAPAVCCameraManager@@XZ");
	render = inGame("?GELGetRenderCamera@CCameraManager@@QAEPAVCCamera@@XZ");
	if (!man || !render || !(p = man()) || !(p = render(p)) || !peek(p + 0x34, &p, 4) || !p || !peek(p + 0x90, w, sizeof w))
		return;
	for (i = 0; i < 3; i++) {
		l = w[4 * i] * w[4 * i] + w[4 * i + 1] * w[4 * i + 1] + w[4 * i + 2] * w[4 * i + 2];
		if (!(l > 0.98f && l < 1.02f))
			return;
	}
	for (k = 0; k < 3; k++) {
		eye.r[k] = eye.side < 0 ? -w[k] : w[k]; eye.u[k] = w[4 + k]; eye.f[k] = w[8 + k]; eye.at[k] = w[12 + k];
	}
	eye.ok = 1;
}
static float along(const float *a, const float *b) { return a[0] * b[0] + a[1] * b[1] + a[2] * b[2]; }

/* The ground and the houses stand in the world without being turned, so their
   matrices show whether this really is the camera of the picture, and which
   side of it is the right one. */
static void eyeVote(const float *m, float ww)
{
	float x, l, h;
	lookEye();
	if (!eye.ok || eye.seen + eye.not > 40)
		return;
	l = along(m, m); h = along(m + 4, m + 4);
	if (!(l > 1e-12f && h > 1e-12f) || along(m + 8 + 4, eye.f) < 0.9995f * root(ww) || along(m + 4, eye.u) < 0.9995f * root(h))
		return;
	x = along(m, eye.r) / root(l);
	if (x > 0.9995f)
		eye.seen++;
	else if (x < -0.9995f)
		eye.not++;
}

/* writes where a light is in this picture, also outside of it */
static void lampAt(u32 i, float *k)
{
	float f = along(lamp[i].way, eye.f), x, y, out = 9;
	k[0] = k[1] = -9; k[3] = 1;
	if (f > 0.02f) {
		x = along(lamp[i].way, eye.r) / f / now.x; y = along(lamp[i].way, eye.u) / f / now.y;
		k[0] = 0.5f + 0.5f * x; k[1] = 0.5f - 0.5f * y;
		x = (x < 0 ? -x : x) - 1; y = (y < 0 ? -y : y) - 1;
		out = x > y ? x : y;
	}
	/* never 0: the level has this light, so no other one takes its place */
	k[2] = out <= 0 ? 1 : out < 1 ? 1 - out : 0;
	if (k[2] < 0.011f)
		k[2] = 0.011f;
}
static int lampsKnown(void) { return eye.ok && eye.side && now.votes && (lamp[0].known || lamp[1].known || lamp[2].known); }
static void putLamps(IDirect3DDevice9 *d, IDirect3DSurface9 *to)
{
	u32 i;
	for (i = 0; i < 3; i++)
		if (lamp[i].known) {
			D3DVIEWPORT9 v = { i, 0, 1, 1, 0, 1 };
			float k[4];
			lampAt(i, k);
			IDirect3DDevice9_SetPixelShaderConstantF(d, 3, k, 1);
			quadAt(d, to, &v, finders[4]);
		}
}

/* the direction of a place in the picture a search was made of; 0 when that is nothing, or too near the edge */
static int wayOf(const float *p, float least, float edge, float *d)
{
	float x = p[0] * 2 - 1, y = 1 - p[1] * 2, l;
	int k;
	if (p[2] < least || x < -edge || x > edge || y < -edge || y > edge)
		return 0;
	for (k = 0; k < 3; k++)
		d[k] = search.f[k] + search.r[k] * x * search.x + search.u[k] * y * search.y;
	l = root(along(d, d));
	for (k = 0; k < 3; k++)
		d[k] /= l;
	return 1;
}

static float skyMid[3];
static int skyMidKnown;
static void settle(u32 i, const float *d, const char *name)
{
	memcpy(lamp[i].way, d, sizeof lamp[i].way);
	lamp[i].known = 1;
	lamp[i].other = lamp[i].sure = 0;
	say("the %s stays where it is now, %d%% up (%d %d, view %d %d, middle %d %d %d)", name, (int)(d[1] * 100), (int)(d[0] * 100), (int)(d[2] * 100),
	    (int)(search.x * 1000), (int)(search.y * 1000), (int)(skyMid[0] * 10), (int)(skyMid[1] * 10), (int)(skyMid[2] * 10));
}

/* A sun that is known by its look only. It has to be at the same place a few
   times, as magic before the sky can look like it for a moment. Behind a roof
   or a mast the white around it is still there, and the middle of that is
   beside the sun. So a light only moves the one that is known when there is as
   much of it, or when the sky is open where the sun should be and it is not. */
static void learnLook(const float *p)
{
	float d[3], c, much, open = p[4], white = p[5];
	int k, need = 2;
	if (!search.had[3] || lamp[1].known || (lamp[0].known && !lamp[0].look))
		return;
	if (!wayOf(p, 0.09f, 0.96f, d)) {
		lamp[0].other = 0;
		return;
	}
	c = along(d, search.f);
	much = p[3] * search.x * search.y * c * c * c * 1000; /* the same in every view, and at its edge */
	if (lamp[0].known && along(d, lamp[0].way) > 0.998f) {
		lamp[0].other = 0;
		if (much < 0.7f * lamp[0].much)
			return;
		c = much > 1.25f * lamp[0].much ? 1 : 0.2f; /* more than ever before: this is the whole sun */
		for (k = 0; k < 3; k++)
			lamp[0].way[k] += (d[k] - lamp[0].way[k]) * c;
		if (much > lamp[0].much)
			lamp[0].much = much;
		else
			lamp[0].much += (much - lamp[0].much) * 0.05f;
		lamp[0].sure++;
		return;
	}
	if (lamp[0].known) {
		static int told;
		int seen = search.had[4] && open > 0.5f, more = much > 1.25f * lamp[0].much;
		if (told < 30) {
			told++;
			say("white in the sky %d %d %d, %d%% of the sun; where the sun is: %s, %d%% white", (int)(d[0] * 100), (int)(d[1] * 100), (int)(d[2] * 100),
			    (int)(much / (lamp[0].much + 1e-6f) * 100), !search.had[4] ? "out of view" : seen ? "open" : "covered", (int)(white * 100));
		}
		if (!more && (seen ? white > 0.25f : much < 0.7f * lamp[0].much)) {
			lamp[0].other = 0;
			return;
		}
		need = seen && white <= 0.25f ? 6 : more ? 10 : 20;
	}
	if (!lamp[0].other || along(d, lamp[0].next) <= 0.998f) {
		memcpy(lamp[0].next, d, sizeof d);
		lamp[0].other = 1;
	} else if (++lamp[0].other > need) {
		settle(0, d, "sun, known by its look,");
		lamp[0].look = 1;
		lamp[0].much = much;
	}
}

/* What a search has found becomes a direction. One that is near the edge does
   not count, as a part of the light may be cut off. */
static void learn(const float *p)
{
	static const char *const name[] = { "sun", "moon", "brightest sky" };
	u32 i;
	int k;
	learnLook(p + 12);
	for (i = 0; i < 3; i++, p += 4) {
		float b = p[3], d[3];
		if (!search.had[i] || !wayOf(p, 0.01f, 0.8f, d))
			continue;
		if (i < 2 && lamp[0].look) /* the real one counts, and at night there is no sun */
			memset(&lamp[0], 0, sizeof lamp[0]);
		if (i == 2 && lamp[2].known && b < lamp[2].bright + 0.05f) {
			lamp[2].sure++;
			continue; /* another part of the sky, but no brighter one */
		}
		if (lamp[i].known && along(d, lamp[i].way) > 0.998f) {
			for (k = 0; k < 3; k++)
				lamp[i].way[k] += (d[k] - lamp[i].way[k]) * 0.2f;
			lamp[i].other = 0;
			lamp[i].sure++;
		} else if (!lamp[i].known || (lamp[i].other && along(d, lamp[i].next) > 0.998f && ++lamp[i].other > 3)) {
			settle(i, d, name[i]);
			lamp[i].bright = b;
		} else if (!lamp[i].other || along(d, lamp[i].next) <= 0.998f) {
			memcpy(lamp[i].next, d, sizeof d);
			lamp[i].other = 1;
		}
	}
}

/* how many pictures to wait before the next search: once a place is sure, hardly any are needed */
static u32 patience(void)
{
	u32 i;
	int quick = !lamp[0].known && !lamp[1].known;
	if (search.had[3] && lamp[0].other) /* is that the sun? */
		return 15;
	for (i = 0; i < 3; i++)
		quick |= lamp[i].other || (i < 2 && inMask[i] && lamp[i].sure < 4);
	/* a light that has not come yet can only be where one did not look before */
	if (!quick && lamp[0].look) /* that one is looked after */
		return 240;
	return !quick || (search.tries >= 40 && along(eye.f, search.f) > 0.97f) ? 600 : search.tries < 40 ? 15 : 120;
}

/* A search every now and then, into a picture of its own. The game never waits
   for the graphics card because of it: the numbers come some pictures later. */
static void searching(IDirect3DDevice9 *d, IDirect3DTexture9 *from)
{
	static float got[20];
	IDirect3DSurface9 *s, *t;
	u32 i;
	if (spotBroken || !finders[7] || !finders[8] || !eye.ok || !eye.side || !now.votes)
		return;
	if (search.frame) {
		if (frames - search.frame < 3)
			return;
		for (i = 0; i < TELLS; i++) {
			DWORD n = 0;
			HRESULT r;
			if (!(told_ >> i & 1))
				continue;
			if ((r = IDirect3DQuery9_GetData(tells[i], &n, sizeof n, 0)) == S_FALSE && frames - search.frame < 600)
				return; /* the others will not be there either */
			if (r != S_OK) {
				search.frame = 0;
				return;
			}
			got[i] = (float)n / (float)(MASK / 2 * (MASK / 2));
			got[i] *= got[i];
			told_ &= ~(1u << i);
		}
		search.frame = 0;
		learn(got);
		return;
	}
	if (frames - search.asked < patience() || !eye.seen || eye.not > eye.seen)
		return;
	if (!spot && FAILED(IDirect3DDevice9_CreateTexture(d, 5, 1, 1, D3DUSAGE_RENDERTARGET, D3DFMT_A16B16G16R16F, D3DPOOL_DEFAULT, &spot, NULL)))
		spot = NULL;
	for (i = 0; i < TELLS && spot; i++)
		if (!tells[i] && FAILED(IDirect3DDevice9_CreateQuery(d, D3DQUERYTYPE_OCCLUSION, &tells[i]))) {
			tells[i] = NULL;
			break;
		}
	if (!spot || i < TELLS) {
		spotBroken = 1;
		say("the place of the sun cannot be told");
		return;
	}
	if ((s = surfaceOf(spot)) == NULL)
		return;
	for (i = 0; i < 4; i++) {
		search.had[i] = i == 2 || (i < 2 ? inMask[i] != 0 : !inMask[1] && !lamp[1].known && (!lamp[0].known || lamp[0].look));
		if (search.had[i])
			findOne(d, s, i, i >= 2 ? from : mask[i], 1);
	}
	search.had[4] = 0;
	if (search.had[3] && lamp[0].known) { /* what is there where the sun should be? */
		D3DVIEWPORT9 v = { 4, 0, 1, 1, 0, 1 };
		float k[4];
		lampAt(0, k);
		if (k[0] > 0.03f && k[0] < 0.97f && k[1] > 0.03f && k[1] < 0.97f) {
			IDirect3DDevice9_SetPixelShaderConstantF(d, 3, k, 1);
			IDirect3DDevice9_SetTexture(d, 0, (IDirect3DBaseTexture9 *)from);
			quadAt(d, s, &v, finders[7]);
			IDirect3DDevice9_SetTexture(d, 0, NULL);
			search.had[4] = 1;
		}
	}
	memcpy(search.r, eye.r, sizeof eye.r); memcpy(search.u, eye.u, sizeof eye.u); memcpy(search.f, eye.f, sizeof eye.f);
	search.x = now.x; search.y = now.y;
	search.frame = search.asked = frames;
	search.tries++;
	IDirect3DSurface9_Release(s);
	told_ = 0;
	if ((t = surfaceOf(small[0])) == NULL) {
		search.frame = 0;
		return;
	}
	for (i = 0; i < TELLS; i++)
		if (search.had[i / 4] && SUCCEEDED(IDirect3DQuery9_Issue(tells[i], D3DISSUE_BEGIN))) {
			float k[4] = { ((float)(i / 4) + 0.5f) / 5, (float)(i % 4), MASK / 2, 0 };
			IDirect3DDevice9_SetPixelShaderConstantF(d, 3, k, 1);
			IDirect3DDevice9_SetTexture(d, 0, (IDirect3DBaseTexture9 *)spot);
			quad(d, t, MASK / 2, MASK / 2, finders[8]);
			IDirect3DQuery9_Issue(tells[i], D3DISSUE_END);
			told_ |= 1u << i;
		}
	IDirect3DDevice9_SetTexture(d, 0, NULL);
	IDirect3DSurface9_Release(t);
}

static const WORD plain[][2] = {
	{ D3DRS_ZENABLE, 0 }, { D3DRS_ZWRITEENABLE, 0 }, { D3DRS_ALPHABLENDENABLE, 0 }, { D3DRS_SEPARATEALPHABLENDENABLE, 0 }, { D3DRS_ALPHATESTENABLE, 0 },
	{ D3DRS_STENCILENABLE, 0 }, { D3DRS_SCISSORTESTENABLE, 0 }, { D3DRS_CULLMODE, D3DCULL_NONE }, { D3DRS_FILLMODE, D3DFILL_SOLID }, { D3DRS_FOGENABLE, 0 },
	{ D3DRS_CLIPPLANEENABLE, 0 }, { D3DRS_SRGBWRITEENABLE, 0 }, { D3DRS_COLORWRITEENABLE, 15 }, { D3DRS_BLENDOP, D3DBLENDOP_ADD },
	{ D3DRS_SRCBLEND, D3DBLEND_SRCALPHA }, { D3DRS_DESTBLEND, D3DBLEND_INVSRCALPHA },
};

/* What the effects change on the device, and only that. A state block would
   also bind the index buffer of the game again. The game fills that buffer anew
   for every panel of its menus, right before it is drawn, and after a state
   block the panels came out with the wrong corners joined. */
#define PLAIN (sizeof plain / sizeof plain[0])
static const BYTE samplerStates[] = { D3DSAMP_ADDRESSU, D3DSAMP_ADDRESSV, D3DSAMP_MINFILTER, D3DSAMP_MAGFILTER, D3DSAMP_MIPFILTER, D3DSAMP_SRGBTEXTURE };
#define INPUTS 5 /* picture, depth, light, result of the first step, shine */
#define SAMPLER (sizeof samplerStates / sizeof samplerStates[0])
static struct {
	DWORD rs[PLAIN], ss[INPUTS][SAMPLER], fvf;
	IDirect3DBaseTexture9 *tex[INPUTS];
	IDirect3DVertexDeclaration9 *decl;
	IDirect3DVertexShader9 *vs;
	IDirect3DPixelShader9 *ps;
	IDirect3DVertexBuffer9 *vb; /* drawing from memory lets go of it */
	UINT at, stride;
	float c[32];
	D3DVIEWPORT9 view;
	RECT cut;
} was;

static struct { DWORD rs[10], ss[4][SAMPLER]; u32 rsN, rsNew, ssNew[4]; const DWORD (*to)[2]; IDirect3DBaseTexture9 *tex[4]; float c[32]; } wet;
static void waterKeep(IDirect3DDevice9 *d, const DWORD (*to)[2], u32 n, IDirect3DTexture9 *const *tex)
{
	u32 i, k;
	wet.to = to;
	wet.rsN = n;
	wet.rsNew = 0;
	for (i = 0; i < n; i++) {
		wet.rs[i] = ~to[i][1];
		IDirect3DDevice9_GetRenderState(d, to[i][0], &wet.rs[i]);
		if (wet.rs[i] != to[i][1]) {
			IDirect3DDevice9_SetRenderState(d, to[i][0], to[i][1]);
			wet.rsNew |= 1u << i;
		}
	}
	for (i = 0; i < 4; i++) { /* picture, distance, light, the colour of it all */
		wet.ssNew[i] = 0;
		for (k = 0; k < SAMPLER; k++) {
			DWORD v = k < 2 ? D3DTADDRESS_CLAMP : k < 4 ? (i ? D3DTEXF_POINT : D3DTEXF_LINEAR) : 0;
			wet.ss[i][k] = ~v;
			IDirect3DDevice9_GetSamplerState(d, i, samplerStates[k], &wet.ss[i][k]);
			if (wet.ss[i][k] != v) {
				IDirect3DDevice9_SetSamplerState(d, i, samplerStates[k], v);
				wet.ssNew[i] |= 1u << k;
			}
		}
		if (FAILED(IDirect3DDevice9_GetTexture(d, i, &wet.tex[i])))
			wet.tex[i] = NULL;
		IDirect3DDevice9_SetTexture(d, i, (IDirect3DBaseTexture9 *)tex[i]);
	}
	IDirect3DDevice9_GetPixelShaderConstantF(d, 0, wet.c, 8);
}
static void waterBack(IDirect3DDevice9 *d, IDirect3DVertexShader9 *v, IDirect3DPixelShader9 *p)
{
	u32 i, k;
	for (i = 0; i < wet.rsN; i++)
		if (wet.rsNew >> i & 1)
			IDirect3DDevice9_SetRenderState(d, wet.to[i][0], wet.rs[i]);
	for (i = 0; i < 4; i++) {
		for (k = 0; k < SAMPLER; k++)
			if (wet.ssNew[i] >> k & 1)
				IDirect3DDevice9_SetSamplerState(d, i, samplerStates[k], wet.ss[i][k]);
		IDirect3DDevice9_SetTexture(d, i, wet.tex[i]);
		if (wet.tex[i])
			IDirect3DBaseTexture9_Release(wet.tex[i]);
		wet.tex[i] = NULL;
	}
	IDirect3DDevice9_SetPixelShaderConstantF(d, 0, wet.c, 8);
	IDirect3DDevice9_SetVertexShader(d, v);
	IDirect3DDevice9_SetPixelShader(d, p);
}

static DWORD gameFvf; /* what the game has set last, or 0 when that was a layout */
static void keep(IDirect3DDevice9 *d)
{
	u32 i, k;
	memset(&was, 0, sizeof was);
	for (i = 0; i < PLAIN; i++)
		IDirect3DDevice9_GetRenderState(d, plain[i][0], &was.rs[i]);
	for (i = 0; i < INPUTS; i++) {
		for (k = 0; k < SAMPLER; k++)
			IDirect3DDevice9_GetSamplerState(d, i, samplerStates[k], &was.ss[i][k]);
		if (FAILED(IDirect3DDevice9_GetTexture(d, i, &was.tex[i])))
			was.tex[i] = NULL;
	}
	was.fvf = gameFvf; /* Windows names one also when the game has set a layout of its own, that says more than a format can */
	if (FAILED(IDirect3DDevice9_GetVertexDeclaration(d, &was.decl)))
		was.decl = NULL;
	if (FAILED(IDirect3DDevice9_GetVertexShader(d, &was.vs)))
		was.vs = NULL;
	if (FAILED(IDirect3DDevice9_GetPixelShader(d, &was.ps)))
		was.ps = NULL;
	if (FAILED(IDirect3DDevice9_GetStreamSource(d, 0, &was.vb, &was.at, &was.stride)))
		was.vb = NULL;
	IDirect3DDevice9_GetPixelShaderConstantF(d, 0, was.c, 8);
	IDirect3DDevice9_GetViewport(d, &was.view);
	IDirect3DDevice9_GetScissorRect(d, &was.cut);
}

/* after the render targets, as those change the viewport */
static void putBack(IDirect3DDevice9 *d)
{
	u32 i, k;
	for (i = 0; i < PLAIN; i++)
		IDirect3DDevice9_SetRenderState(d, plain[i][0], was.rs[i]);
	for (i = 0; i < INPUTS; i++) {
		for (k = 0; k < SAMPLER; k++)
			IDirect3DDevice9_SetSamplerState(d, i, samplerStates[k], was.ss[i][k]);
		IDirect3DDevice9_SetTexture(d, i, was.tex[i]);
		if (was.tex[i])
			IDirect3DBaseTexture9_Release(was.tex[i]);
	}
	if (was.fvf)
		IDirect3DDevice9_SetFVF(d, was.fvf);
	else if (was.decl)
		IDirect3DDevice9_SetVertexDeclaration(d, was.decl);
	IDirect3DDevice9_SetVertexShader(d, was.vs);
	IDirect3DDevice9_SetPixelShader(d, was.ps);
	IDirect3DDevice9_SetStreamSource(d, 0, was.vb, was.at, was.stride);
	IDirect3DDevice9_SetPixelShaderConstantF(d, 0, was.c, 8);
	IDirect3DDevice9_SetViewport(d, &was.view);
	IDirect3DDevice9_SetScissorRect(d, &was.cut);
	if (was.decl)
		IDirect3DVertexDeclaration9_Release(was.decl);
	if (was.vs)
		IDirect3DVertexShader9_Release(was.vs);
	if (was.ps)
		IDirect3DPixelShader9_Release(was.ps);
	if (was.vb)
		IDirect3DVertexBuffer9_Release(was.vb);
	memset(&was, 0, sizeof was);
}

static int targets(IDirect3DDevice9 *d, const D3DSURFACE_DESC *b)
{
	if (copy && (b->Width != copyDesc.Width || b->Height != copyDesc.Height || b->Format != copyDesc.Format))
		noTargets();
	if (copy)
		return 1;
	copyDesc = *b;
	if (FAILED(IDirect3DDevice9_CreateTexture(d, b->Width, b->Height, 1, D3DUSAGE_RENDERTARGET, b->Format, D3DPOOL_DEFAULT, &copy, NULL)) ||
	    FAILED(IDirect3DDevice9_CreateTexture(d, (b->Width + 1) / 2, (b->Height + 1) / 2, 1, D3DUSAGE_RENDERTARGET, D3DFMT_A8R8G8B8, D3DPOOL_DEFAULT, &work, NULL)) ||
	    FAILED(IDirect3DDevice9_CreateTexture(d, 3, 1, 1, D3DUSAGE_RENDERTARGET, D3DFMT_A16B16G16R16F, D3DPOOL_DEFAULT, &light, NULL))) {
		say("effect error: no room for a copy of the screen");
		broken = 1;
		return 0;
	}
	return 1;
}

static int makeWide(IDirect3DDevice9 *d, UINT w, UINT h)
{
	if (wideN || wideBroken)
		return !wideBroken;
	for (; wideN < WIDE && (wideN < 2 || h > 12); wideN++) {
		w = (w + 1) / 2;
		h = (h + 1) / 2;
		if (FAILED(IDirect3DDevice9_CreateTexture(d, w, h, 1, D3DUSAGE_RENDERTARGET, D3DFMT_A16B16G16R16F, D3DPOOL_DEFAULT, &wide[wideN], NULL))) {
			wide[wideN] = NULL;
			wideBroken = 1;
			say("no room for soft light");
			return 0;
		}
		wideW[wideN] = w;
		wideH[wideN] = h;
	}
	return 1;
}

static void wideStep(IDirect3DDevice9 *d, u32 from, u32 to, float weight, IDirect3DPixelShader9 *p)
{
	float k[4] = { 1.0f / (float)wideW[from], 1.0f / (float)wideH[from], weight, 0 };
	IDirect3DSurface9 *s = surfaceOf(wide[to]);
	if (!s)
		return;
	IDirect3DDevice9_SetPixelShaderConstantF(d, 3, k, 1);
	IDirect3DDevice9_SetTexture(d, 0, (IDirect3DBaseTexture9 *)wide[from]);
	quad(d, s, wideW[to], wideH[to], p);
	IDirect3DDevice9_SetTexture(d, 0, NULL);
	IDirect3DSurface9_Release(s);
}

/* the first step of an effect, spread softly into wide[0] */
static int spread(IDirect3DDevice9 *d, IDirect3DPixelShader9 *first, int much)
{
	IDirect3DSurface9 *s;
	u32 i;
	if ((s = surfaceOf(wide[0])) == NULL)
		return 0;
	quad(d, s, wideW[0], wideH[0], first);
	IDirect3DSurface9_Release(s);
	for (i = 1; i < wideN; i++)
		wideStep(d, i - 1, i, 1, spreader[0]);
	IDirect3DDevice9_SetRenderState(d, D3DRS_ALPHABLENDENABLE, 1);
	for (i = wideN - 1; i > 0; i--)
		wideStep(d, i, i - 1, i == 1 ? 1 : (i == 2 ? 0.7f : 0.4f) + (i == 2 ? 0.03f : 0.055f) * (float)(much - 1), spreader[1]); /* the finest size is only there to be spread, or edges would show */
	IDirect3DDevice9_SetRenderState(d, D3DRS_ALPHABLENDENABLE, 0);
	return 1;
}

/* runs the effects of the scene, or the others */
static void draw(IDirect3DDevice9 *d, int scene)
{
	IDirect3DSurface9 *back = NULL, *to = NULL, *half = NULL, *dot = NULL, *rt[4] = { 0 }, *ds = NULL;
	D3DSURFACE_DESC b;
	float c[20];
	u32 i, k;
	DWORD t = GetTickCount() - started;
	if (FAILED(IDirect3DDevice9_GetBackBuffer(d, 0, 0, D3DBACKBUFFER_TYPE_MONO, &back)))
		return;
	IDirect3DSurface9_GetDesc(back, &b);
	if (!targets(d, &b))
		goto end;
	if (FAILED(IDirect3DTexture9_GetSurfaceLevel(copy, 0, &to)) || FAILED(IDirect3DTexture9_GetSurfaceLevel(work, 0, &half)) ||
	    FAILED(IDirect3DTexture9_GetSurfaceLevel(light, 0, &dot)))
		goto end;
	keep(d);
	for (i = 0; i < 4; i++)
		if (FAILED(IDirect3DDevice9_GetRenderTarget(d, i, &rt[i])))
			rt[i] = NULL;
	if (FAILED(IDirect3DDevice9_GetDepthStencilSurface(d, &ds)))
		ds = NULL;
	if (now.inScene || SUCCEEDED(IDirect3DDevice9_BeginScene(d))) {
		for (i = 1; i < 4; i++)
			if (rt[i])
				IDirect3DDevice9_SetRenderTarget(d, i, NULL);
		IDirect3DDevice9_SetRenderTarget(d, 0, back);
		IDirect3DDevice9_SetDepthStencilSurface(d, NULL); /* it is read now */
		for (i = 0; i < sizeof plain / sizeof plain[0]; i++)
			IDirect3DDevice9_SetRenderState(d, plain[i][0], plain[i][1]);
		for (i = 0; i < INPUTS; i++) {
			IDirect3DDevice9_SetSamplerState(d, i, D3DSAMP_ADDRESSU, D3DTADDRESS_CLAMP);
			IDirect3DDevice9_SetSamplerState(d, i, D3DSAMP_ADDRESSV, D3DTADDRESS_CLAMP);
			IDirect3DDevice9_SetSamplerState(d, i, D3DSAMP_MINFILTER, i == 1 || i == 2 || i == 4 ? D3DTEXF_POINT : D3DTEXF_LINEAR);
			IDirect3DDevice9_SetSamplerState(d, i, D3DSAMP_MAGFILTER, i == 1 || i == 2 || i == 4 ? D3DTEXF_POINT : D3DTEXF_LINEAR);
			IDirect3DDevice9_SetSamplerState(d, i, D3DSAMP_MIPFILTER, D3DTEXF_NONE);
			IDirect3DDevice9_SetSamplerState(d, i, D3DSAMP_SRGBTEXTURE, 0);
			IDirect3DDevice9_SetTexture(d, i, NULL);
		}
		IDirect3DDevice9_SetFVF(d, D3DFVF_XYZW | D3DFVF_TEX1);
		IDirect3DDevice9_SetVertexShader(d, vs);
		c[0] = (float)b.Width; c[1] = (float)b.Height; c[2] = 1.0f / c[0]; c[3] = 1.0f / c[1];
		c[4] = (float)(t % 3600000) / 1000.0f; c[5] = (float)(frames & 0xffff); c[6] = c[7] = 0;
		c[8] = now.a; c[9] = now.b; c[10] = now.x; c[11] = now.y;
		c[12] = 0; c[13] = c[14] = c[15] = 0;
		if (now.upVotes > 3) {
			memcpy(now.up, now.nextUp, sizeof now.up);
			now.upKnown = 1;
		}
		c[16] = now.up[0]; c[17] = now.up[1]; c[18] = now.up[2]; c[19] = (float)now.upKnown;
		IDirect3DDevice9_SetPixelShaderConstantF(d, 0, c, 5);
		if (scene && lightN && makeSmall(d)) { /* before the effects change the picture */
			int fixed = lampsKnown(); /* what is not known yet is where this picture has it */
			for (i = 0; i < 2; i++)
				if (!fixed || !lamp[i].known)
					findOne(d, dot, i, inMask[i] ? mask[i] : NULL, 0);
			if (SUCCEEDED(IDirect3DDevice9_StretchRect(d, back, NULL, to, NULL, D3DTEXF_NONE))) {
				IDirect3DDevice9_SetTexture(d, 1, (IDirect3DBaseTexture9 *)depthTex);
				if (!fixed || !lamp[2].known)
					findOne(d, dot, 2, copy, 0);
				if (!(eye.ok && eye.side) && !inMask[0] && !inMask[1]) /* with the camera a search has to be sure of it first */
					findOne(d, dot, 3, copy, 0);
				IDirect3DDevice9_SetTexture(d, 1, (IDirect3DBaseTexture9 *)depthTex);
				searching(d, copy);
				lit = 1;
			}
			if (fixed)
				putLamps(d, dot);
		}
		for (k = 0; k < fxN; k++) {
			if (fx[k].depth != scene)
				continue;
			IDirect3DDevice9_SetTexture(d, 0, NULL);
			IDirect3DDevice9_SetTexture(d, 3, NULL);
			if (FAILED(IDirect3DDevice9_StretchRect(d, back, NULL, to, NULL, D3DTEXF_NONE)))
				break;
			IDirect3DDevice9_SetTexture(d, 0, (IDirect3DBaseTexture9 *)copy);
			if (scene)
				IDirect3DDevice9_SetTexture(d, 1, (IDirect3DBaseTexture9 *)depthTex);
			if (fx[k].light)
				IDirect3DDevice9_SetTexture(d, 2, (IDirect3DBaseTexture9 *)light);
			if (fx[k].shine)
				IDirect3DDevice9_SetTexture(d, 4, metalFresh ? (IDirect3DBaseTexture9 *)metal : NULL);
			if (fx[k].wide && fx[k].first && makeWide(d, b.Width, b.Height) && spread(d, fx[k].first, fx[k].wide)) {
				IDirect3DDevice9_SetTexture(d, 0, (IDirect3DBaseTexture9 *)copy);
				IDirect3DDevice9_SetTexture(d, 3, (IDirect3DBaseTexture9 *)wide[0]);
			} else if (fx[k].first) {
				quad(d, half, (b.Width + 1) / 2, (b.Height + 1) / 2, fx[k].first);
				IDirect3DDevice9_SetTexture(d, 3, (IDirect3DBaseTexture9 *)work);
			}
			quad(d, back, b.Width, b.Height, fx[k].main);
		}
		for (i = 0; i < INPUTS; i++)
			IDirect3DDevice9_SetTexture(d, i, NULL);
		if (!now.inScene)
			IDirect3DDevice9_EndScene(d);
	}
	for (i = 0; i < 4; i++)
		if (rt[i])
			IDirect3DDevice9_SetRenderTarget(d, i, rt[i]);
	IDirect3DDevice9_SetDepthStencilSurface(d, ds);
	putBack(d);
end:
	for (i = 0; i < 4; i++)
		if (rt[i])
			IDirect3DSurface9_Release(rt[i]);
	if (ds)
		IDirect3DSurface9_Release(ds);
	if (to)
		IDirect3DSurface9_Release(to);
	if (half)
		IDirect3DSurface9_Release(half);
	if (dot)
		IDirect3DSurface9_Release(dot);
	IDirect3DSurface9_Release(back);
}

#define SCENE 20 /* with fewer 3D draws it is a menu or a loading screen */

static void sceneDone(IDirect3DDevice9 *d)
{
	now.done = 1;
	if ((sceneN || lightN) && depthTex && now.votes && now.deep >= SCENE && !off && !broken) {
		static int told;
		if (!told) {
			told = 1;
			say("scene found");
		}
		{
			LONGLONG t = ticks();
			draw(d, 1);
			waterFresh = 0; /* the copy has been used for the effects */
			paceAdd(t);
		}
	}
}

/* Before everything the game draws. The menus begin where 3D things are
   followed by flat ones, and hardly any 3D things come after that. The glow of
   the game is flat too, so the picture before is asked which place it was. */
static void beforeDraw(IDirect3DDevice9 *d)
{
	int flat = now.flat || now.rhw;
	if (!BUSY || !now.onBack)
		return;
	if (!flat) {
		now.deep++;
		camera();
	} else if (now.last == 1) {
		if (now.gap < GAPS)
			atGap[now.gap] = now.deep;
		if (now.gap == useGap && !now.done)
			sceneDone(d);
		now.gap++;
	}
	now.last = flat ? 2 : 1;
}

/* A cleared picture starts again. When only the depth is cleared after nearly
   everything is drawn, the scene was complete, and this is the last chance. */
static void beforeClear(IDirect3DDevice9 *d, DWORD n, DWORD what)
{
	if (!BUSY || !now.onBack || n)
		return;
	if (what & D3DCLEAR_TARGET) {
		waterFresh = metalFresh = 0;
		inMask[0] = inMask[1] = skyDraw = skySeen = skyFirst = 0;
		now.done = now.votes = now.sized = now.upVotes = 0;
		now.deep = now.gap = now.last = 0;
	} else if ((what & D3DCLEAR_ZBUFFER) && !now.done && now.deep >= SCENE && now.deep * 10 >= now.before * 9)
		sceneDone(d);
}


/* The game is about to draw something. If that is the sun or the moon, it goes
   into the mask as well. */
/* The parts of a sky move with the camera, all from one middle. Nothing else in
   the world has its middle there. */
static int fromSkyMid(void)
{
	float x = now.m[3] - skyMid[0], y = now.m[7] - skyMid[1], w = now.m[15] - skyMid[2];
	return skyMidKnown && (skySeen || skyWas) && x * x + y * y + w * w < 1;
}

static int skyDrawn(IDirect3DDevice9 *d, const Drawn *g)
{
	static const D3DRENDERSTATETYPE rs[] = { D3DRS_ZENABLE, D3DRS_SCISSORTESTENABLE, D3DRS_FOGENABLE, D3DRS_COLORWRITEENABLE, D3DRS_STENCILENABLE };
	static u32 told;
	IDirect3DSurface9 *rt = NULL, *ds = NULL, *to;
	D3DVIEWPORT9 v, mv;
	RECT sc;
	DWORD old[5], w = 0;
	u32 part = SKY_NONE, i, k;
	int new, quiet = 0, glow = 0;
	if (!BUSY || off || broken || !now.onBack || now.flat || now.rhw || now.done)
		return 0;
	skyDraw++;
	for (i = 0; i < 4; i++)
		if (skyAt[i] > part)
			part = skyAt[i];
	if (part == SKY_NONE)
		return 0;
	if (part != SKY_STAR && part != SKY_GLOW) {
		skyMid[0] = now.m[3]; skyMid[1] = now.m[7]; skyMid[2] = now.m[15];
		skyMidKnown = 1;
		skySeen = skyDraw;
		if (!skyFirst)
			skyFirst = skyDraw;
	} else if (!fromSkyMid() && !(skySeen && skyDraw - skySeen <= 24) && !(skyWas && skyDraw < skyWas && skyWas - skyDraw <= 24)) { /* its texture is used for sparks too */
		static u32 left;
		if (skySeen && !(left & 1u << part)) {
			left |= 1u << part;
			say("a %s that is not one of the sky: %u after it, %d %d %d from its middle", part == SKY_GLOW ? "glow" : "star", skyDraw - skySeen,
			    (int)(now.m[3] - skyMid[0]), (int)(now.m[7] - skyMid[1]), (int)(now.m[15] - skyMid[2]));
		}
		return 0;
	}
	glow = part == SKY_GLOW;
	if (glow)
		part = SKY_SUN;
	/* The sky is behind everything. When it writes its own depth, that is left
	   out, so that it can be told from what stands in front. */
	IDirect3DDevice9_GetRenderState(d, D3DRS_ZWRITEENABLE, &w);
	if (w) {
		IDirect3DDevice9_SetRenderState(d, D3DRS_ZWRITEENABLE, 0);
		quiet = 1;
	}
	k = part == SKY_MOON;
	if (part == SKY_PART || !lightN || maskBroken || inMask[k] > part) /* the sun itself, where there is one, and not the star */
		return quiet;
	new = inMask[k] != part;
	if (!mask[k] && FAILED(IDirect3DDevice9_CreateTexture(d, MASK, MASK, 1, D3DUSAGE_RENDERTARGET, D3DFMT_A8R8G8B8, D3DPOOL_DEFAULT, &mask[k], NULL))) {
		mask[k] = NULL;
		maskBroken = 1;
		say("no room to look for the sun and the moon");
		return quiet;
	}
	if ((to = surfaceOf(mask[k])) == NULL)
		return quiet;
	if (FAILED(IDirect3DDevice9_GetRenderTarget(d, 0, &rt)) || FAILED(IDirect3DDevice9_GetViewport(d, &v)) || FAILED(IDirect3DDevice9_GetScissorRect(d, &sc)))
		goto end;
	if (FAILED(IDirect3DDevice9_GetDepthStencilSurface(d, &ds)))
		ds = NULL;
	for (i = 0; i < 5; i++)
		IDirect3DDevice9_GetRenderState(d, rs[i], &old[i]);
	if (!(told & 1u << part)) {
		told |= 1u << part;
		say("%s found%s", part == SKY_MOON ? "moon" : glow ? "sun (a glow)" : part == SKY_SUN ? "sun" : "star", w ? ", the sky writes depth" : "");
	}
	IDirect3DDevice9_SetDepthStencilSurface(d, NULL);
	IDirect3DDevice9_SetRenderTarget(d, 0, to);
	for (i = 0; i < 5; i++)
		IDirect3DDevice9_SetRenderState(d, rs[i], i == 3 ? 15 : 0);
	if (new)
		IDirect3DDevice9_Clear(d, 0, NULL, D3DCLEAR_TARGET, 0, 1, 0);
	mv.X = v.X * MASK / screenW; mv.Y = v.Y * MASK / screenH;
	mv.Width = v.Width * MASK / screenW; mv.Height = v.Height * MASK / screenH;
	mv.MinZ = 0; mv.MaxZ = 1;
	if (mv.Width && mv.Height) {
		IDirect3DDevice9_SetViewport(d, &mv);
		if (g->indexed)
			IDirect3DDevice9_DrawIndexedPrimitive(d, g->t, g->b, g->m, g->v, g->a, g->n);
		else
			IDirect3DDevice9_DrawPrimitive(d, g->t, g->a, g->n);
		inMask[k] = part;
	}
	IDirect3DDevice9_SetRenderTarget(d, 0, rt);
	IDirect3DDevice9_SetDepthStencilSurface(d, ds);
	IDirect3DDevice9_SetViewport(d, &v);
	IDirect3DDevice9_SetScissorRect(d, &sc);
	for (i = 0; i < 5; i++)
		IDirect3DDevice9_SetRenderState(d, rs[i], old[i]);
end:
	if (rt)
		IDirect3DSurface9_Release(rt);
	if (ds)
		IDirect3DSurface9_Release(ds);
	IDirect3DSurface9_Release(to);
	return quiet;
}

/* A copy of a vertex shader in which everything that is written to the place on
   the screen is written to texture coordinate 7 too. */
static IDirect3DVertexShader9 *withPlace(IDirect3DDevice9 *d, IDirect3DVertexShader9 *v)
{
	IDirect3DVertexShader9 *n = NULL;
	UINT size = 0;
	DWORD *a, *b;
	u32 i, k, o = 1, len, end, found = 0;
	for (i = 0; i < shineVsN; i++)
		if (shineVs[i].old == v)
			return shineVs[i].with;
	if (shineVsN == sizeof shineVs / sizeof shineVs[0] || FAILED(IDirect3DVertexShader9_GetFunction(v, NULL, &size)) || size < 8 || size > 65536 || size % 4)
		return NULL;
	a = get(size);
	b = get(size * 2);
	end = size / 4;
	if (a && b && SUCCEEDED(IDirect3DVertexShader9_GetFunction(v, a, &size)) && (a[0] >> 16) == 0xfffe && (a[0] >> 8 & 255) >= 1 && (a[0] >> 8 & 255) <= 2) {
		b[0] = a[0];
		for (i = 1; i < end && a[i] != 0xffff; i += len) {
			if ((a[i] & 0xffff) == 0xfffe)
				len = 1 + (a[i] >> 16 & 0x7fff);
			else if ((a[0] >> 8 & 255) == 2)
				len = 1 + (a[i] >> 24 & 15);
			else if ((a[i] & 0xffff) == 0x51)
				len = 6;
			else
				for (len = 1; i + len < end && a[i + len] >> 31; len++)
					;
			if (i + len > end)
				break;
			for (k = 0; k < len; k++)
				b[o + k] = a[i + k];
			o += len;
			if ((a[i] & 0xffff) != 0xfffe && (a[i] & 0xffff) != 0x51 && len > 1 && (a[i + 1] & 0xf0001fff) == 0xc0000000) { /* oPos */
				for (k = 0; k < len; k++)
					b[o + k] = a[i + k];
				b[o + 1] = 0xe0000007 | (a[i + 1] & 0x000f0000);
				o += len;
				found = 1;
			}
		}
		b[o] = 0xffff;
		if (!found || i >= end || a[i] != 0xffff || FAILED(IDirect3DDevice9_CreateVertexShader(d, b, &n)))
			n = NULL;
	}
	drop(a);
	drop(b);
	shineVs[shineVsN].old = v;
	shineVs[shineVsN++].with = n;
	if (!n)
		say("shine: a vertex shader cannot be used");
	return n;
}

static void shineDrawn(IDirect3DDevice9 *d, const Drawn *g)
{
	static const D3DRENDERSTATETYPE rs[] = { D3DRS_ALPHABLENDENABLE, D3DRS_ALPHATESTENABLE, D3DRS_ZWRITEENABLE, D3DRS_ZFUNC, D3DRS_COLORWRITEENABLE, D3DRS_STENCILENABLE, D3DRS_FOGENABLE, D3DRS_SRGBWRITEENABLE };
	static const DWORD to[] = { 0, 0, 0, D3DCMP_LESSEQUAL, 15, 0, 0, 0 };
	static Drawn last;
	static float lastM[16];
	static int told;
	IDirect3DSurface9 *rt = NULL, *out;
	IDirect3DVertexShader9 *old = setVs, *with;
	D3DVIEWPORT9 v;
	RECT sc;
	DWORD was[8];
	u32 i, k;
	for (k = 0; k < 4 && !shineAt[k]; k++)
		;
	if (k == 4 || !shineN || off || broken || metalBroken || !now.onBack || now.flat || now.rhw || now.done || !setVs || !depthTex)
		return;
	if (metalFresh) {
		int same = last.indexed == g->indexed && last.t == g->t && last.b == g->b && last.m == g->m && last.v == g->v && last.a == g->a && last.n == g->n;
		for (i = 0; i < 16 && same; i++)
			same = lastM[i] == now.m[i];
		if (same)
			return;
	}
	if ((with = withPlace(d, setVs)) == NULL)
		return;
	if (!metal && FAILED(IDirect3DDevice9_CreateTexture(d, screenW, screenH, 1, D3DUSAGE_RENDERTARGET, D3DFMT_G16R16F, D3DPOOL_DEFAULT, &metal, NULL))) {
		metal = NULL;
		metalBroken = 1;
		say("shine: no room for it");
		return;
	}
	if ((out = surfaceOf(metal)) == NULL)
		return;
	if (FAILED(IDirect3DDevice9_GetRenderTarget(d, 0, &rt)) || FAILED(IDirect3DDevice9_GetViewport(d, &v)) || FAILED(IDirect3DDevice9_GetScissorRect(d, &sc)))
		goto end;
	for (i = 0; i < 8; i++)
		IDirect3DDevice9_GetRenderState(d, rs[i], &was[i]);
	IDirect3DDevice9_SetRenderTarget(d, 0, out);
	if (!metalFresh)
		IDirect3DDevice9_Clear(d, 0, NULL, D3DCLEAR_TARGET, 0, 1, 0);
	IDirect3DDevice9_SetViewport(d, &v);
	IDirect3DDevice9_SetScissorRect(d, &sc);
	for (i = 0; i < 8; i++)
		IDirect3DDevice9_SetRenderState(d, rs[i], to[i]);
	IDirect3DDevice9_SetVertexShader(d, with);
	IDirect3DDevice9_SetPixelShader(d, shiner[k]);
	if (g->indexed)
		IDirect3DDevice9_DrawIndexedPrimitive(d, g->t, g->b, g->m, g->v, g->a, g->n);
	else
		IDirect3DDevice9_DrawPrimitive(d, g->t, g->a, g->n);
	metalFresh = 1;
	last = *g;
	memcpy(lastM, now.m, sizeof lastM);
	IDirect3DDevice9_SetVertexShader(d, old);
	IDirect3DDevice9_SetPixelShader(d, setPs);
	IDirect3DDevice9_SetRenderTarget(d, 0, rt);
	IDirect3DDevice9_SetViewport(d, &v);
	IDirect3DDevice9_SetScissorRect(d, &sc);
	for (i = 0; i < 8; i++)
		IDirect3DDevice9_SetRenderState(d, rs[i], was[i]);
	if (!told) {
		told = 1;
		say("shine found");
	}
end:
	if (rt)
		IDirect3DSurface9_Release(rt);
	IDirect3DSurface9_Release(out);
}

/* how long shader code of version 1 is, in words, with its end */
static u32 codeLength(const DWORD *c)
{
	u32 i = 1;
	while (i < 4096 && c[i] != 0xffff)
		i += (c[i] & 0xffff) == 0xfffe ? 1 + (c[i] >> 16 & 0x7fff) : 1; /* a remark, or a word */
	return i + 1;
}

/* The water has two pixel shaders, one for the light around it and one for each
   lamp and the sun. Which of them a level uses depends on its lights.
   tex t0; add r0, v1, v0; mul r0.rgb, r0, t0
   def c0; tex t0; tex t1; tex t3; dp3_sat t1, t0_bx2, t1_bx2; mul t3, t3, v1.a */
static int isWater(const DWORD *c)
{
	static const DWORD around[] = { 0x42, 0xb00f0000, 2, 0x800f0000, 0x90e40001, 0x90e40000, 5, 0x80070000, 0x80e40000, 0xb0e40000, 0xffff };
	static const DWORD lamp[] = { 0x42, 0xb00f0000, 0x42, 0xb00f0001, 0x42, 0xb00f0003, 8, 0xb01f0001, 0xb4e40000, 0xb4e40001, 5, 0xb00f0003, 0xb0e40003, 0x90ff0001 };
	u32 i, k = 0, w, no[2] = { 0, 0 };
	if (c[0] != 0xffff0101)
		return 0;
	for (i = 1; i < 400;) {
		if ((c[i] & 0xffff) == 0xfffe) {
			i += 1 + (c[i] >> 16 & 0x7fff);
			continue;
		}
		if (!k && c[i] == 0x51) { /* def */
			i += 6;
			continue;
		}
		w = c[i++];
		no[0] |= k >= sizeof around / 4 || w != around[k];
		no[1] |= w != lamp[k];
		k++;
		if (!no[0] && k == sizeof around / 4)
			return 1;
		if (!no[1] && k == sizeof lamp / 4)
			return 2;
		if ((no[0] && no[1]) || w == 0xffff)
			return 0;
	}
	return 0;
}

/* Which constant holds the colour of the water: the one after the other number
   of the water, in mul oD0.w or oD1.w, rN, number.x. */
static int tintOf(const DWORD *c)
{
	u32 n, i;
	if (c[0] != 0xfffe0101)
		return -1;
	n = codeLength(c);
	for (i = 1; i + 3 < n; i++) {
		if (c[i] == 5 && (c[i + 1] & 0xfffffffe) == 0xd0080000 && (c[i + 2] & 0xf0000000) == 0x80000000 && (c[i + 3] & 0xff00f800) == 0xa0000000)
			return (c[i + 3] & 0x7ff) + 1;
	}
	return -1;
}

/* where the camera is, as the object that is drawn sees it: the place that is
   at 0, 0 of the screen at distance 0 */
static int eyeOf(const float *m, float *p)
{
	const float *a = m, *b = m + 4, *c = m + 12;
	float k[3], d;
	int i;
	for (i = 0; i < 3; i++)
		k[i] = b[(i + 1) % 3] * c[(i + 2) % 3] - b[(i + 2) % 3] * c[(i + 1) % 3];
	d = a[0] * k[0] + a[1] * k[1] + a[2] * k[2];
	if (!(d > 1e-12f || d < -1e-12f))
		return 0;
	for (i = 0; i < 3; i++) {
		int x = (i + 1) % 3, y = (i + 2) % 3;
		p[i] = -(a[3] * k[i] + b[3] * (c[x] * a[y] - c[y] * a[x]) + c[3] * (a[x] * b[y] - a[y] * b[x])) / d;
	}
	p[3] = 1;
	return 1;
}

/* The distances are worked out from the matrices of what is drawn, which are
   not exact. Tiny differences between two pictures are not a new camera. */
static const float *steady(void)
{
	static float c[4];
	const float n[4] = { now.a, now.b, now.x, now.y };
	int i, same = 1;
	for (i = 0; i < 4; i++) {
		float e = n[i] - c[i], z = i ? 0.002f * (n[i] < 0 ? -n[i] : n[i]) : 2e-5f;
		same &= e < z && e > -z;
	}
	for (i = 0; i < 4; i++)
		c[i] += (n[i] - c[i]) * (same ? 0.03f : 1);
	return c;
}

static float *direction(float *to, const float *m);
static float behindCam[4]; /* the camera it was taken with */
/* the picture and the depth behind the water */
static int waterSceneNow(IDirect3DDevice9 *d)
{
	IDirect3DSurface9 *back = NULL, *to = NULL, *out = NULL, *ds = NULL, *dot;
	D3DSURFACE_DESC b;
	const float *c = steady();
	float mix[8] = { airKnown ? 0.05f : 1, 0, airKnown ? 0 : 1, 0 }, side[4]; /* and which way is up, as water lies flat */
	u32 i;
	int ok = 0;
	if (FAILED(IDirect3DDevice9_GetBackBuffer(d, 0, 0, D3DBACKBUFFER_TYPE_MONO, &back)))
		return 0;
	IDirect3DSurface9_GetDesc(back, &b);
	if (!targets(d, &b))
		goto end;
	if (!deep && FAILED(IDirect3DDevice9_CreateTexture(d, b.Width, b.Height, 1, D3DUSAGE_RENDERTARGET, D3DFMT_R32F, D3DPOOL_DEFAULT, &deep, NULL))) {
		deep = NULL;
		waterBroken = 1;
		say("water: no room for the depth behind it");
		goto end;
	}
	to = surfaceOf(copy);
	out = surfaceOf(deep);
	if (!to || !out || FAILED(IDirect3DDevice9_StretchRect(d, back, NULL, to, NULL, D3DTEXF_NONE)))
		goto end;
	if (FAILED(IDirect3DDevice9_GetDepthStencilSurface(d, &ds)))
		ds = NULL;
	keep(d);
	IDirect3DDevice9_SetTexture(d, 1, NULL);
	IDirect3DDevice9_SetDepthStencilSurface(d, NULL);
	for (i = 0; i < PLAIN; i++)
		IDirect3DDevice9_SetRenderState(d, plain[i][0], plain[i][1]);
	for (i = 0; i < SAMPLER; i++)
		IDirect3DDevice9_SetSamplerState(d, 1, samplerStates[i], i < 2 ? D3DTADDRESS_CLAMP : i < 4 ? D3DTEXF_POINT : 0);
	IDirect3DDevice9_SetFVF(d, D3DFVF_XYZW | D3DFVF_TEX1);
	IDirect3DDevice9_SetVertexShader(d, vs);
	IDirect3DDevice9_SetPixelShaderConstantF(d, 2, c, 1);
	IDirect3DDevice9_SetTexture(d, 1, (IDirect3DBaseTexture9 *)depthTex);
	quad(d, out, b.Width, b.Height, flatten);
	IDirect3DDevice9_SetTexture(d, 1, NULL);
	memcpy(behindCam, c, sizeof behindCam);
	if (light && lit && lampsKnown() && (dot = surfaceOf(light)) != NULL) { /* for the sun on the waves, in this very picture */
		putLamps(d, dot);
		IDirect3DSurface9_Release(dot);
	}
	if (airMix && !air && FAILED(IDirect3DDevice9_CreateTexture(d, 2, 1, 1, D3DUSAGE_RENDERTARGET, D3DFMT_A16B16G16R16F, D3DPOOL_DEFAULT, &air, NULL)))
		air = NULL;
	if (airMix && air && (dot = surfaceOf(air)) != NULL) {
		for (i = 0; i < SAMPLER; i++)
			IDirect3DDevice9_SetSamplerState(d, 0, samplerStates[i], i < 2 ? D3DTADDRESS_CLAMP : i < 4 ? D3DTEXF_LINEAR : 0);
		IDirect3DDevice9_SetTexture(d, 0, (IDirect3DBaseTexture9 *)copy);
		IDirect3DDevice9_SetTexture(d, 1, NULL);
		IDirect3DDevice9_SetRenderTarget(d, 0, dot); /* the depth was drawn just before and is read now */
		IDirect3DDevice9_SetTexture(d, 1, (IDirect3DBaseTexture9 *)deep);
		mix[1] = c[1] / (1 - c[0]) * 0.5f; /* the sky begins there */
		mix[4] = direction(side, now.m)[1] * c[2]; mix[5] = direction(side, now.m + 4)[1] * c[3]; mix[6] = direction(side, now.m + 12)[1];
		IDirect3DDevice9_SetPixelShaderConstantF(d, 3, mix, 2);
		IDirect3DDevice9_SetRenderState(d, D3DRS_ALPHABLENDENABLE, airKnown);
		quad(d, dot, 2, 1, airMix);
		IDirect3DDevice9_SetTexture(d, 0, NULL);
		IDirect3DDevice9_SetTexture(d, 1, NULL);
		IDirect3DSurface9_Release(dot);
		airKnown = 1;
	}
	IDirect3DDevice9_SetRenderTarget(d, 0, back);
	IDirect3DDevice9_SetDepthStencilSurface(d, ds);
	putBack(d);
	ok = waterFresh = 1;
end:
	if (ds)
		IDirect3DSurface9_Release(ds);
	if (to)
		IDirect3DSurface9_Release(to);
	if (out)
		IDirect3DSurface9_Release(out);
	IDirect3DSurface9_Release(back);
	return ok;
}
static int waterScene(IDirect3DDevice9 *d)
{
	LONGLONG t = ticks();
	int ok = waterSceneNow(d);
	pace.scenes++;
	paceAdd(t);
	return ok;
}

static float *direction(float *to, const float *m)
{
	float l = root(m[0] * m[0] + m[1] * m[1] + m[2] * m[2]);
	to[0] = m[0] / l; to[1] = m[1] / l; to[2] = m[2] / l; to[3] = 0;
	return to;
}

/* 
   The sea is cut into patches, and sixteen at a time go into a buffer, behind
   those before. When it is full another one is begun, and then the first again,
   so in a large sea even the place in the buffer comes back. What tells a new
   piece from a repetition is that the game says again where the points are.
   Buffers that are not filled anew hold the same thing all the time. */
static int sameNumbers(const float *a, const float *b, int n)
{
	while (n--)
		if (*a++ != *b++)
			return 0;
	return 1;
}
static void *bufferOf(IDirect3DDevice9 *d, UINT *at, u32 *set)
{
	IDirect3DVertexBuffer9 *vb = NULL;
	D3DVERTEXBUFFER_DESC q;
	UINT z;
	*at = *set = 0;
	if (SUCCEEDED(IDirect3DDevice9_GetStreamSource(d, 0, &vb, at, &z)) && vb) {
		if (SUCCEEDED(IDirect3DVertexBuffer9_GetDesc(vb, &q)) && (q.Usage & D3DUSAGE_DYNAMIC))
			*set = streams;
		IDirect3DVertexBuffer9_Release(vb);
	}
	return vb;
}
static int sameDraw(const Drawn *a, const Drawn *b) { return a->indexed == b->indexed && a->t == b->t && a->b == b->b && a->m == b->m && a->v == b->v && a->a == b->a && a->n == b->n; }
static int drawnBefore(void *vb, UINT at, u32 set, const Drawn *g)
{
	u32 i, n;
	if (pouredIn != frames + 1) {
		pouredIn = frames + 1;
		pouredN = 0;
	}
	n = pouredN < POURED ? pouredN : POURED;
	for (i = 0; i < n; i++)
		if (poured[i].vb == vb && poured[i].at == at && poured[i].set == set && sameDraw(&poured[i].g, g) && sameNumbers(poured[i].m, now.m, 16))
			return 1;
	return 0;
}
static void pour(void *vb, UINT at, u32 set, const Drawn *g)
{
	u32 i = pouredN++ % POURED;
	poured[i].vb = vb;
	poured[i].at = at;
	poured[i].set = set;
	poured[i].g = *g;
	memcpy(poured[i].m, now.m, sizeof now.m);
}

/* The lamps come and go as one walks, so the colour of water changes slowly. All
   pieces of a sea that have the same colour in this picture share one, so that
   there is no edge between them. raw is the colour that the game has for it. */
static struct Lake *lakeOf(void *vb, const Drawn *g, const float *raw)
{
	u32 i, k, best = 0, like = 64;
	float least = 1e9f;
	for (i = 0; i < 64; i++) {
		float off_ = 0;
		if (lakes[i].seen < lakes[best].seen)
			best = i;
		if (!lakes[i].seen || lakes[i].vb != vb || lakes[i].b != g->b || lakes[i].a != g->a)
			continue;
		for (k = 0; k < 4; k++)
			off_ += (raw[k] - lakes[i].raw[k]) * (raw[k] - lakes[i].raw[k]);
		if (lakes[i].seen == frames + 1 && off_ > 0)
			continue; /* another one, that has its colour already */
		if (off_ < least) {
			least = off_;
			like = i;
		}
	}
	if (like < 64)
		return lakes + like;
	memset(lakes + best, 0, sizeof lakes[0]);
	lakes[best].vb = vb;
	lakes[best].b = g->b;
	lakes[best].a = g->a;
	return lakes + best;
}

static HRESULT drawPlain(IDirect3DDevice9 *d, const Drawn *g)
{
	return g->indexed ? IDirect3DDevice9_DrawIndexedPrimitive(d, g->t, g->b, g->m, g->v, g->a, g->n) : IDirect3DDevice9_DrawPrimitive(d, g->t, g->a, g->n);
}

/* draws water in the way of a mod, or says no. Most shaders add something to the
   water of the game: that is drawn as always, and theirs on top of it, once for
   each piece. Others take its place, and then nothing of the game's is drawn. */
static int waterDrawn(IDirect3DDevice9 *d, const Drawn *g, HRESULT *r)
{
	struct Lake *lake;
	void *vb;
	UINT at;
	static u32 told;
	float c[32];
	static const DWORD instead[][2] = { { D3DRS_ALPHABLENDENABLE, 0 }, { D3DRS_ALPHATESTENABLE, 0 } }; /* what is behind is in it already */
	static const DWORD over[][2] = { { D3DRS_ALPHABLENDENABLE, 1 }, { D3DRS_ALPHATESTENABLE, 0 }, { D3DRS_SEPARATEALPHABLENDENABLE, 0 }, { D3DRS_BLENDOP, D3DBLENDOP_ADD },
		{ D3DRS_SRCBLEND, D3DBLEND_ONE }, { D3DRS_DESTBLEND, D3DBLEND_INVSRCALPHA }, { D3DRS_ZWRITEENABLE, 0 }, { D3DRS_FOGENABLE, 0 },
		{ D3DRS_COLORWRITEENABLE, 7 }, /* what the game keeps in the fourth part is its own */
		{ D3DRS_DEPTHBIAS, 0xb6800000 } }; /* -4e-6: the places are worked out by another shader, so they are not the same to the last bit */
	IDirect3DTexture9 *tex[4];
	DWORD t = GetTickCount() - started;
	u32 i, k, set;
	if (!water || !setPs)
		return 0;
	for (i = 0; i < 8 && waterOld[i] != setPs; i++)
		;
	if (i == 8)
		return 0;
	for (k = 0; k < waterVsN && waterVs[k].old != setVs; k++)
		;
	if (off || broken || waterBroken || !now.onBack || now.flat || now.rhw || !depthTex || !surface || !(now.b < 0) || !eyeOf(now.m, c + 12)) {
		if (!(told & 1)) {
			told |= 1;
			say("water found, but not drawn anew for now: %d%d%d%d%d%d%d%d", off, broken, waterBroken, now.onBack, now.flat, now.rhw, depthTex != NULL, now.b < 0);
		}
		return 0;
	}
	vb = bufferOf(d, &at, &set);
	if (drawnBefore(vb, at, set, g)) {
		if (waterOver)
			return 0; /* the light of a lamp, which the game adds as always */
		*r = D3D_OK;
		return 1;
	}
	if (!waterFresh && !waterScene(d))
		return 0;
	if (!(told & 2)) {
		told |= 2;
		say(k < waterVsN ? "water found" : "water found, its colour is not known");
	}
	c[0] = (float)copyDesc.Width; c[1] = (float)copyDesc.Height; c[2] = 1.0f / c[0]; c[3] = 1.0f / c[1];
	c[4] = (float)(t % 3600000) / 1000.0f; c[5] = (float)(frames & 0xffff); c[6] = c[7] = 0;
	memcpy(c + 8, behindCam, sizeof behindCam);
	if (k == waterVsN || FAILED(IDirect3DDevice9_GetVertexShaderConstantF(d, waterVs[k].tint, c + 28, 1)) || !(c[28] + c[29] + c[30] > 0.01f && c[28] + c[29] + c[30] < 1000)) {
		c[28] = 0.2f; c[29] = 0.26f; c[30] = 0.31f; c[31] = 0.6f; /* what most levels have */
	}
	pour(vb, at, set, g);
	lake = lakeOf(vb, g, c + 28);
	if (lake->seen != frames + 1) {
		for (i = 0; i < 4; i++) {
			lake->tint[i] = lake->seen ? lake->tint[i] + (c[28 + i] - lake->tint[i]) * 0.04f : c[28 + i];
			lake->raw[i] = c[28 + i];
		}
		lake->seen = frames + 1;
	}
	memcpy(c + 28, lake->tint, sizeof lake->tint);
	direction(c + 16, now.m);
	direction(c + 20, now.m + 4);
	direction(c + 24, now.m + 12);
	tex[0] = copy; tex[1] = deep; tex[2] = lit ? light : NULL; tex[3] = air;
	if (waterOver) { /* the game first, with its own shader and texture */
		*r = drawPlain(d, g);
		waterKeep(d, over, sizeof over / sizeof over[0], tex);
	} else
		waterKeep(d, instead, sizeof instead / sizeof instead[0], tex);
	IDirect3DDevice9_SetPixelShaderConstantF(d, 0, c, 8);
	IDirect3DDevice9_SetVertexShader(d, surface);
	IDirect3DDevice9_SetPixelShader(d, water);
	if (waterOver)
		drawPlain(d, g);
	else
		*r = drawPlain(d, g);
	waterBack(d, setVs, setPs);
	return 1;
}

static int peek(const void *a, void *out, SIZE_T n);

/* What the game program's code for broken things found, see runtime/debris. It
   has a section of its own, with the address of its notes at the start. */
static u32 section(u32 first, u32 second) /* where a section of the game program is in memory, by the start of its name */
{
	char *b = (char *)GetModuleHandleA(NULL);
	u32 h[10], at = 0, i, n[6];
	if (peek(b + 0x3c, &at, 4) && peek(b + at, n, 24))
		for (at += 24 + (n[5] & 0xffff), i = n[1] >> 16; i && peek(b + at, h, 40); i--, at += 40)
			if (h[0] == first && h[1] == second)
				return (u32)b + h[3];
	return 0;
}

/* What the first person view does and what keeps it away, see runtime/walk. */
static void firstPerson(void)
{
	static const char *const why[] = { "shown", "off", "waits, a scene has the camera", "waits, the camera is not ready",
		"waits, another camera is in use", "waits, the camera does something else", "waits, no hero to look from", "waits, the hero plays an animation" };
	static u32 at, last[3] = { -1, -1, -1 }, said;
	static int looked;
	u32 v[3]; /* keys, why, kind */
	if (!looked) {
		looked = 1;
		at = section(0x7865682e, 0x6d61); /* .hexam */
		if (at && !peek((void *)at, &at, 4))
			at = 0;
		if (at)
			say("first person: ready, press F");
	}
	if (!at || said > 200 || !peek((void *)(at + 108), v, 12) || (!v[0] && !v[1]))
		return;
	if (v[1] > 7 || (v[0] == last[0] && v[1] == last[1] && (v[2] == last[2] || v[1] != 5)))
		return;
	said++;
	say("first person: %s (key pressed %u times, camera %d)", why[v[1]], v[0], (int)v[2]);
	last[0] = v[0], last[1] = v[1], last[2] = v[2];
}

/* the camera that the mouse moves around the hero, see around() in runtime/walk */
static void mouseCamera(DWORD tick)
{
	static u32 at, next, last[3], said;
	static int looked;
	struct { u32 moves, wheels, seen; float want, dist; u32 bad; } v;
	if (!looked) {
		looked = 1;
		at = section(0x7865682e, 0x6d61); /* .hexam */
		if (at && !peek((void *)at, &at, 4))
			at = 0;
	}
	if (!at || said > 100 || (int)(tick - next) < 0)
		return;
	next = tick + 5000;
	if (!peek((void *)(at + 340), &v, sizeof v) || (v.seen == last[2] && v.moves == last[0]))
		return;
	said++;
	say("mouse camera: %u pictures, moved %u times, wheel %u times, %u of %u cm away, %u refused", v.seen - last[2], v.moves - last[0], v.wheels - last[1], (u32)(v.dist * 100), (u32)(v.want * 100), v.bad);
	last[0] = v.moves, last[1] = v.wheels, last[2] = v.seen;
}

static void brokenThings(void)
{
	typedef struct { float len, size, move, fade; u32 nodes; char shown[68], moving[68]; } Note;
	static const struct { u32 n; Note note[16]; u32 broke, kept; } *notes;
	static u32 told, broke, kept;
	static int looked;
	if (!looked) {
		u32 at = section(0x7865682e, 0x6461); /* .hexad */
		looked = 1;
		if (at)
			peek((void *)(at + 12), &notes, 4);
		if (notes)
			say("broken things: ready");
	}
	for (; notes && told < notes->n && told < 16; told++) {
		const Note *o = notes->note + told;
		say("a broken thing: %u parts, %u long, sizes from %d, places from %d, colours from %d, %s %s", o->nodes, (u32)o->len,
		    o->size > o->len ? -1 : (int)o->size, o->move > o->len ? -1 : (int)o->move, o->fade > o->len ? -1 : (int)o->fade, o->shown, o->moving);
	}
	if (notes && (broke != notes->broke || kept != notes->kept) && broke < 100) {
		broke = notes->broke, kept = notes->kept;
		say("broken things: %u broke, %u of them stay", broke, kept);
	}
}

static void beforeShow(IDirect3DDevice9 *d)
{
	DWORD tick = GetTickCount(), pid = 0;
	int k;
	u32 i;
	frames++;
	if (IDirect3DDevice9_TestCooperativeLevel(d) != D3D_OK)
		return;
	if (!now.done)
		sceneDone(d);
	useGap = GAPS;
	for (i = 0; i < now.gap && i < GAPS; i++)
		if (now.deep >= SCENE && (now.deep - atGap[i]) * 10 <= now.deep) {
			useGap = i;
			break;
		}
	waterFresh = metalFresh = 0;
	skyWas = skyFirst;
	inMask[0] = inMask[1] = skyDraw = skySeen = skyFirst = 0;
	now.before = now.deep;
	now.done = now.votes = now.sized = now.upVotes = 0;
	now.deep = now.gap = now.last = 0;
	if (frames == 1 || (int)(tick - fxLook) >= 0) {
		fxLook = tick + 1000;
		brokenThings();
		firstPerson();
		mouseCamera(tick);
		loadEffects(d);
	}
	k = GetAsyncKeyState(VK_F9) < 0;
	if (k && !keyDown) {
		GetWindowThreadProcessId(GetForegroundWindow(), &pid);
		if (pid == GetCurrentProcessId())
			off = !off;
	}
	keyDown = k;
	if (fxN > sceneN && !off && !broken)
		draw(d, 0);
}

/* ------------------------------------------------- crashes, debugging */
static HMODULE exe;
static int debugOn;
static DWORD zoneLook;
static char zone[64];

static int peek(const void *a, void *out, SIZE_T n)
{
	SIZE_T got = 0;
	return ReadProcessMemory(GetCurrentProcess(), a, out, n, &got) && got == n;
}

static void *inGame(const char *name) { return (void *)GetProcAddress(exe, name); }

/* the level the game is in, or nothing */
static const char *zoneAt(u32 off, char *b)
{
	void *(__cdecl *world)(void) = inGame("?GetWorld@@YAPAVCWorld@@XZ");
	void *w = world ? world() : NULL;
	char *n = NULL;
	u32 i;
	b[0] = 0;
	/* CWorld keeps the level at +12 and the one being loaded at +16. A level has its name at +36. */
	if (!w || !peek((char *)w + off, &w, 4) || !w || !peek((char *)w + 36, &n, 4) || !n)
		return b;
	for (i = 0; i < sizeof zone - 1 && peek(n + i, b + i, 1) && b[i] > 32 && b[i] < 127; i++)
		;
	b[i] = 0;
	return b;
}

/* where the player stands; the function that once printed it knows */
static int placeNow(float *p)
{
	const unsigned char *f = inGame("?PrintPlayerPosition@@YAXXZ");
	char *a;
	if (!f || f[6] != 0x8b || f[7] != 0x0d || !peek(f + 8, &a, 4) || !peek(a, &a, 4) || !a)
		return 0;
	return peek(a + 0x90, &a, 4) && a && peek(a + 0x44, &a, 4) && a && peek(a + 0x18, p, 12);
}

/* wsprintf knows no fractions */
static char *number(char *b, float f)
{
	int v;
	if (!(f > -1e7f && f < 1e7f)) {
		lstrcpynA(b, "?", 2);
		return b;
	}
	v = (int)(f * 100);
	wsprintfA(b, v < 0 ? "-%u.%02u" : "%u.%02u", (u32)(v < 0 ? -v : v) / 100, (u32)(v < 0 ? -v : v) % 100);
	return b;
}

static LPTOP_LEVEL_EXCEPTION_FILTER before;
static MODULEENTRY32 mods[160];
static u32 modN;
static LONG crashed;

static const char *module(u32 a, u32 *off)
{
	u32 i;
	for (i = 0; i < modN; i++)
		if (a - (u32)(UINT_PTR)mods[i].modBaseAddr < mods[i].modBaseSize) {
			*off = a - (u32)(UINT_PTR)mods[i].modBaseAddr;
			return mods[i].szModule;
		}
	*off = a;
	return NULL;
}

static void call(u32 a)
{
	u32 off;
	const char *m = module(a, &off);
	if (m)
		say("  %s+%x", m, off);
	else
		say("  %08x", a);
}

/* only addresses that follow a call can be where a function was called from */
static int afterCall(u32 a)
{
	unsigned char b[7];
	u32 off;
	if (!module(a, &off) || !peek((void *)(UINT_PTR)(a - 7), b, 7))
		return 0;
	return b[2] == 0xe8 || (b[5] == 0xff && (b[6] & 0x38) == 0x10) || (b[4] == 0xff && (b[5] & 0x38) == 0x10) || (b[1] == 0xff && (b[2] & 0x38) == 0x10);
}

static LONG WINAPI onCrash(EXCEPTION_POINTERS *e)
{
	static char p[MAX_PATH * 2], next[sizeof zone], x[24], y[24], z[24];
	static MEMORYSTATUS ms;
	static SYSTEMTIME t;
	static float at[3];
	const EXCEPTION_RECORD *r = e->ExceptionRecord;
	const CONTEXT *c = e->ContextRecord;
	HANDLE h, log = logFile;
	const char *m;
	char *b;
	u32 i, n, o, v[2];
	if (InterlockedExchange(&crashed, 1))
		goto on;
	path(p, "crash.txt");
	if ((h = CreateFileA(p, GENERIC_WRITE, FILE_SHARE_READ, NULL, CREATE_ALWAYS, 0, NULL)) == INVALID_HANDLE_VALUE)
		goto on;
	logFile = h; /* say() goes there now */
	GetLocalTime(&t);
	say("time: %04u-%02u-%02u %02u:%02u:%02u", t.wYear, t.wMonth, t.wDay, t.wHour, t.wMinute, t.wSecond);
	h = CreateToolhelp32Snapshot(TH32CS_SNAPMODULE, 0);
	if (h != INVALID_HANDLE_VALUE) {
		mods[0].dwSize = sizeof mods[0];
		if (Module32First(h, &mods[0]))
			for (modN = 1; modN < 160; modN++) {
				mods[modN].dwSize = sizeof mods[0];
				if (!Module32Next(h, &mods[modN]))
					break;
			}
		CloseHandle(h);
	}
	m = module((u32)(UINT_PTR)r->ExceptionAddress, &o);
	say("error: %08x at %s+%x", r->ExceptionCode, m ? m : "address ", o);
	if (r->ExceptionCode == EXCEPTION_ACCESS_VIOLATION && r->NumberParameters >= 2)
		say("access: %s %08x", r->ExceptionInformation[0] == 1 ? "writing" : r->ExceptionInformation[0] == 8 ? "running" : "reading", (u32)r->ExceptionInformation[1]);
	say("running for: %u seconds, %u pictures", (GetTickCount() - started) / 1000, frames);
	say("level: %s", zone[0] ? zone : "none");
	if (*zoneAt(16, next) && lstrcmpA(next, zone))
		say("loading: %s", next);
	if (placeNow(at))
		say("place: %s %s %s", number(x, at[0]), number(y, at[1]), number(z, at[2]));
	ms.dwLength = sizeof ms;
	GlobalMemoryStatus(&ms);
	say("memory: %u of %u MB of address space free", (u32)(ms.dwAvailVirtual >> 20), (u32)(ms.dwTotalVirtual >> 20));
	say("layer: %u textures replaced, %u shaders%s%s", replaced, fxN, off ? " (off)" : "", debugOn ? ", debugging" : "");
	say("registers: eax %08x ebx %08x ecx %08x edx %08x esi %08x edi %08x ebp %08x esp %08x eip %08x", c->Eax, c->Ebx, c->Ecx, c->Edx, c->Esi, c->Edi, c->Ebp, c->Esp, c->Eip);
	say("calls:");
	call(c->Eip);
	for (i = 0, n = c->Ebp; i < 40 && peek((void *)(UINT_PTR)n, v, 8) && v[0] > n && v[1]; i++, n = v[0])
		call(v[1]);
	say("on the stack:"); /* finds callers that keep no frame, and some leftovers */
	for (i = n = 0; i < 1024 && n < 60 && peek((void *)(UINT_PTR)(c->Esp + 4 * i), v, 4); i++)
		if (afterCall(v[0])) {
			call(v[0]);
			n++;
		}
	say("modules:");
	for (i = 0; i < modN; i++)
		say("  %08x %08x %s", (u32)(UINT_PTR)mods[i].modBaseAddr, mods[i].modBaseSize, mods[i].szModule);
	if ((b = readAll("about.txt", &n)) != NULL) {
		say("mods:");
		WriteFile(logFile, b, n, &o, NULL);
	}
	say("end");
	CloseHandle(logFile);
	logFile = log;
	say("the game crashed, see crash.txt");
on:
	return before ? before(e) : EXCEPTION_CONTINUE_SEARCH;
}

static void watchCrashes(void)
{
	LPTOP_LEVEL_EXCEPTION_FILTER f = SetUnhandledExceptionFilter(onCrash);
	if (f != onCrash)
		before = f;
}

static int pressed(int key, int *down)
{
	int k = GetAsyncKeyState(key) < 0, was = *down;
	DWORD pid = 0;
	*down = k;
	if (!k || was)
		return 0;
	GetWindowThreadProcessId(GetForegroundWindow(), &pid);
	return pid == GetCurrentProcessId();
}

static void debugKeys(void)
{
	static int f5, f6, f7, f8, f11, pace, paused;
	static const float paces[] = { 1, 0.25f, 3 };
	static const char *const names[] = { "normal", "slow", "fast" };
	char x[24], y[24], z[24];
	float p[3];
	int inLevel = zone[0] != 0;
	if (pressed(VK_F5, &f5) && inLevel) {
		void *(__cdecl *pad)(void) = inGame("?GetDebugPad@@YAPAVCDebugPad@@XZ");
		void(__attribute__((thiscall)) *fly)(void *) = inGame("?DebugPad_ToggleFlyCamera@CDebugPad@@QAEXXZ");
		void *d = pad ? pad() : NULL;
		if (d && fly) {
			say("debug: free camera");
			fly(d);
		}
	}
	if (pressed(VK_F6, &f6)) {
		if (inLevel && placeNow(p))
			say("debug: %s at %s %s %s", zone, number(x, p[0]), number(y, p[1]), number(z, p[2]));
		else
			say("debug: not in a level");
	}
	if (pressed(VK_F7, &f7)) {
		void(__cdecl *speed)(float) = inGame("?SetMasterGameSpeed@@YAXM@Z");
		if (speed) {
			pace = (pace + 1) % 3;
			speed(paces[pace]);
			say("debug: speed %s", names[pace]);
		}
	}
	if (pressed(VK_F8, &f8) && inLevel) {
		void(__cdecl *f)(void) = inGame(paused ? "?UnpauseGame@@YAXXZ" : "?PauseGame@@YAXXZ");
		if (f) {
			f();
			paused = !paused;
			say("debug: %s", paused ? "paused" : "goes on");
		}
	}
	if (pressed(VK_F11, &f11)) {
		void(__cdecl *f)(void) = inGame("?ToggleWireframe@@YAXXZ");
		if (f) {
			f();
			say("debug: wireframe");
		}
	}
}

/* --------------------------------------------- the display in the game */
/* Life, map and quick slots: another size, or out of sight. They are flat and
   come after the scene. The game says whether they are what it shows now, and
   not a menu or a talk. Every corner of the picture is a place of its own, that
   grows or shrinks towards the corner; what is between stays. */
static float hudSize = 1;
static int hudKey, hudGone, hudNow, hudDown;

typedef struct { Drawn g; const void *v, *i; UINT z; D3DFORMAT f; } Any; /* v: the points come along with the call */

static HRESULT drawAny(IDirect3DDevice9 *d, const Any *a)
{
	const Drawn *g = &a->g;
	if (a->v)
		return g->indexed ? IDirect3DDevice9_DrawIndexedPrimitiveUP(d, g->t, g->m, g->v, g->n, a->i, a->f, a->v, a->z) : IDirect3DDevice9_DrawPrimitiveUP(d, g->t, g->n, a->v, a->z);
	return g->indexed ? IDirect3DDevice9_DrawIndexedPrimitive(d, g->t, g->b, g->m, g->v, g->a, g->n) : IDirect3DDevice9_DrawPrimitive(d, g->t, g->a, g->n);
}

/* once a second: what the editor has written, also while the game runs */
static void hudRead(void)
{
	char *b = readAll("hud.txt", NULL), *p;
	static int hide;
	int v[3] = { 100, 0, 0 }, i;
	if (b)
		for (p = b, i = 0; i < 3 && *p; i++) {
			for (v[i] = 0; *p >= '0' && *p <= '9' && v[i] < 10000; p++)
				v[i] = v[i] * 10 + *p - '0';
			while (*p == ' ' || *p == '\r' || *p == '\n')
				p++;
		}
	drop(b);
	if (v[0] < 40 || v[0] > 200)
		v[0] = 100;
	if (hudSize != v[0] / 100.0f || hudKey != v[1])
		say("display: size %d%%, key %d", v[0], v[1]);
	if (v[2] != hide || !v[1])
		hudGone = v[2];
	hide = v[2];
	hudSize = v[0] / 100.0f;
	hudKey = v[1];
	hudOn = v[0] != 100 || v[1] || v[2];
}

/* before each picture: is the display what the game shows? */
/* The menu of the Esc key, with the question whether to quit, or anything else
   that stops the game. It is drawn over the display, so all of it has to keep
   its size. */
static int menuOpen(void)
{
	static const char *const ask[] = { "?MainMenuActive@@YA_NXZ", "?FrontEndGetActive@@YA_NXZ" };
	void *(__cdecl *speed)(void) = inGame("?GetGameSpeed@@YAPAVCGameSpeed@@XZ");
	unsigned char stopped = 0;
	char *p;
	int i;
	for (i = 0; i < 2; i++) {
		unsigned char (__cdecl *f)(void) = inGame(ask[i]);
		if (f && f())
			return 1;
	}
	return speed && (p = speed()) != NULL && peek(p + 0x28, &stopped, 1) && stopped;
}

static void hudLook(DWORD tick)
{
	static DWORD look;
	void *(__cdecl *scene)(void), *(__cdecl *fader)(void);
	char *p;
	float dark = 0;
	int state = 0;
	if (frames == 1 || (int)(tick - look) >= 0) {
		look = tick + 1000;
		hudRead();
	}
	hudNow = 0;
	if (!hudOn)
		return;
	if (hudKey && pressed(hudKey, &hudDown)) {
		hudGone = !hudGone;
		say("display: %s", hudGone ? "hidden" : "shown");
	}
	scene = inGame("?GetUIScene@@YAPAVCUIScene@@XZ");
	fader = inGame("?GetScreenFader@@YAPAVCScreenFader@@XZ");
	if (!scene || !(p = scene()) || !peek(p + 0x174, &p, 4) || !p || !peek(p + 0xb8, &state, 4) || state != 1)
		return;
	if (fader && (p = fader()) != NULL && peek(p + 0x78, &dark, 4) && dark > 0.001f)
		return; /* the picture is going dark or coming back, with a flat thing over all of it */
	if (menuOpen())
		return;
	hudNow = 1;
}

/* Boxes with text that are wider than the middle: what a sign says, or the name
   of an area. They lie across the borders between the middle and the corners, so
   they are looked for, and all that is within them keeps its size and place. */
typedef struct { float x0, y0, x1, y1; } Box;
static Box boxes[256], panels[4];
static u32 boxesN, panelsN;

static void bands(float *l, float *h) /* the corners reach this far; things keep their shape, so they take less of a wide screen */
{
	*l = 0.34f * 1.7778f * screenH / screenW;
	*h = 0.36f * 1.7778f * screenH / screenW;
	*l = *l > 0.5f ? 0.5f : *l;
	*h = *h > 0.5f ? 0.5f : 1 - *h;
}
static int touch(const Box *a, const Box *b, float by) { return a->x0 <= b->x1 + by && b->x0 <= a->x1 + by && a->y0 <= b->y1 + by && b->y0 <= a->y1 + by; }
static void join(Box *a, const Box *b)
{
	a->x0 = b->x0 < a->x0 ? b->x0 : a->x0; a->y0 = b->y0 < a->y0 ? b->y0 : a->y0;
	a->x1 = b->x1 > a->x1 ? b->x1 : a->x1; a->y1 = b->y1 > a->y1 ? b->y1 : a->y1;
}

static void findPanels(void)
{
	float l, h;
	u32 i, k, again;
	panelsN = 0;
	if (screenW && screenH) {
		bands(&l, &h);
		for (i = 0; i < boxesN && panelsN < 4; i++) {
			Box b = boxes[i];
			float w, t = b.y1 - b.y0, off_;
			if (b.x0 > 0.5f || b.x1 < 0.5f || t < 0.02f)
				continue;
			for (again = 0; again < 8; again++) { /* it may be made of several, side by side */
				w = b.x1 - b.x0;
				for (k = 0; k < boxesN; k++) {
					float up = boxes[k].y0 - b.y0, down = boxes[k].y1 - b.y1;
					if (up < 0.003f && up > -0.003f && down < 0.003f && down > -0.003f && boxes[k].x0 <= b.x1 + 0.002f && boxes[k].x1 >= b.x0 - 0.002f)
						join(&b, boxes + k);
				}
				if (b.x1 - b.x0 == w)
					break;
			}
			w = b.x1 - b.x0;
			off_ = b.x0 + b.x1 - 1;
			if (w < 0.15f || w * t > 0.4f || off_ > 0.012f || off_ < -0.012f || !(b.x0 < l + 0.03f || b.x1 > h - 0.03f))
				continue;
			for (k = 0; k < panelsN && !touch(panels + k, &b, 0.004f); k++)
				;
			if (k < panelsN)
				join(panels + k, &b);
			else
				panels[panelsN++] = b;
		}
		/* its ends are narrow pieces of their own, right at its sides and not higher */
		for (again = 0; again < 3 && panelsN; again++)
			for (k = 0; k < panelsN; k++) {
				Box *p = panels + k, q = *p;
				for (i = 0; i < boxesN; i++) {
					const Box *b = boxes + i;
					float left = b->x1 - p->x0, right = b->x0 - p->x1;
					if (b->x1 - b->x0 < 0.06f && b->y0 >= p->y0 - 0.006f && b->y1 <= p->y1 + 0.006f && ((left < 0.004f && left > -0.004f) || (right < 0.004f && right > -0.004f)))
						join(&q, b);
				}
				if (q.x0 + q.x1 - 1 < 0.02f && q.x0 + q.x1 - 1 > -0.02f) /* both ends or none */
					*p = q;
			}
	}
	boxesN = 0;
}

/* Looks at the places of something flat. Does it cover the whole picture, like a
   flash? Only the smallest things can. The game never waits for this: what it
   fills anew all the time is read without asking the graphics card. */
static DWORD readWay(DWORD usage) { return usage & D3DUSAGE_DYNAMIC ? D3DLOCK_NOOVERWRITE : D3DLOCK_READONLY; }
static int whole(IDirect3DDevice9 *d, const Any *a, const float *by)
{
	IDirect3DVertexBuffer9 *vb = NULL;
	IDirect3DIndexBuffer9 *ib = NULL;
	D3DINDEXBUFFER_DESC id;
	D3DVERTEXBUFFER_DESC vd;
	UINT at = 0, z = a->z, n = a->g.n, i, k, q;
	const char *v = a->v, *x = a->i;
	void *lv = NULL, *lx = NULL;
	float lo[2] = { 9, 9 }, hi[2] = { -9, -9 };
	int wide = a->v ? a->f == D3DFMT_INDEX32 : 0;
	if (n > 2000 || a->g.t < D3DPT_TRIANGLELIST)
		return 0;
	if (!v) {
		if (FAILED(IDirect3DDevice9_GetStreamSource(d, 0, &vb, &at, &z)) || !vb || FAILED(IDirect3DVertexBuffer9_GetDesc(vb, &vd)) || FAILED(IDirect3DVertexBuffer9_Lock(vb, 0, 0, &lv, readWay(vd.Usage))) || !lv)
			goto end;
		v = (char *)lv + at + (a->g.indexed ? a->g.b : (INT)a->g.a) * (INT)z;
		if (a->g.indexed) {
			if (FAILED(IDirect3DDevice9_GetIndices(d, &ib)) || !ib || FAILED(IDirect3DIndexBuffer9_GetDesc(ib, &id)) || FAILED(IDirect3DIndexBuffer9_Lock(ib, 0, 0, &lx, readWay(id.Usage))) || !lx)
				goto end;
			wide = id.Format == D3DFMT_INDEX32;
			x = (char *)lx + a->g.a * (wide ? 4 : 2);
		}
	}
	for (i = 0; i < n; i++) {
		float l[2] = { 9, 9 }, h[2] = { -9, -9 };
		for (q = 0; q < 3; q++) {
			UINT e = a->g.t == D3DPT_TRIANGLELIST ? i * 3 + q : a->g.t == D3DPT_TRIANGLEFAN ? (q ? i + q : 0) : i + q;
			const float *p = (const float *)(v + (a->g.indexed ? wide ? ((const u32 *)x)[e] : ((const WORD *)x)[e] : e) * z);
			for (k = 0; k < 2; k++) {
				const float *m = by + 4 * k;
				float c = p[0] * m[0] + p[1] * m[1] + p[2] * m[2] + m[3];
				if (!(c > -1e6f && c < 1e6f))
					goto end;
				l[k] = c < l[k] ? c : l[k];
				h[k] = c > h[k] ? c : h[k];
			}
		}
		for (k = 0; k < 2; k++) {
			lo[k] = l[k] < lo[k] ? l[k] : lo[k];
			hi[k] = h[k] > hi[k] ? h[k] : hi[k];
		}
		if (boxesN < 256 && (h[0] - l[0] > 0.03f || h[1] - l[1] > 0.08f)) { /* not single letters */
			Box *b = boxes + boxesN, *o = boxesN ? b - 1 : NULL;
			b->x0 = 0.5f + 0.5f * l[0]; b->x1 = 0.5f + 0.5f * h[0];
			b->y0 = 0.5f - 0.5f * h[1]; b->y1 = 0.5f - 0.5f * l[1];
			if (!o || b->x0 != o->x0 || b->x1 != o->x1 || b->y0 != o->y0 || b->y1 != o->y1) /* the other half of the same */
				boxesN++;
		}
	}
end:
	if (lx) IDirect3DIndexBuffer9_Unlock(ib);
	if (ib) IDirect3DIndexBuffer9_Release(ib);
	if (lv) IDirect3DVertexBuffer9_Unlock(vb);
	if (vb) IDirect3DVertexBuffer9_Release(vb);
	return n <= 2 && lo[0] < -0.97f && lo[1] < -0.97f && hi[0] > 0.97f && hi[1] > 0.97f;
}

/* Letters come with their places on the screen worked out. Their shader takes
   no numbers at all, so it knows nothing of the matrix of the other things. */
static int isPlaced(const DWORD *c)
{
	u32 i, n;
	if (c[0] >> 16 != 0xfffe)
		return 0;
	n = codeLength(c);
	for (i = 1; i + 1 < n; i++) {
		if ((c[i] & 0xffff) == 0xfffe)
			i += c[i] >> 16 & 0x7fff;
		else if (c[i] >> 31 && ((c[i] >> 28 & 7) | (c[i] >> 8 & 0x18)) == 2)
			return 0; /* a constant */
	}
	return 1;
}
static int placedNow(void)
{
	u32 i;
	for (i = 0; i < placedVsN; i++)
		if (placedVs[i] == setVs)
			return setVs != NULL;
	return 0;
}
static IDirect3DVertexShader9 *mover(IDirect3DDevice9 *d)
{
	static const char src[] = "float4 X:register(c3);float4 Y:register(c4);void main(float4 p:POSITION,float4 c:COLOR0,float2 t:TEXCOORD0,"
		"out float4 o:POSITION,out float4 k:COLOR0,out float2 a:TEXCOORD0,out float2 b:TEXCOORD1,out float2 e:TEXCOORD2,out float2 f:TEXCOORD3)"
		"{o=float4(dot(p,X),dot(p,Y),p.zw);k=c;a=b=e=f=t;}";
	static int tried;
	ID3DBlob *code = NULL;
	DWORD *c;
	if (!shifted && !tried) {
		tried = 1;
		if ((c = compile(src, sizeof src - 1, "main", "vs_2_0", "the letters of the display", &code)) != NULL && FAILED(IDirect3DDevice9_CreateVertexShader(d, c, &shifted)))
			shifted = NULL;
		if (code)
			code->lpVtbl->Release(code);
	}
	return shifted;
}

static HRESULT part(IDirect3DDevice9 *d, const Any *a, float x0, float y0, float x1, float y1)
{
	RECT r = { (LONG)(x0 * screenW + 0.5f), (LONG)(y0 * screenH + 0.5f), (LONG)(x1 * screenW + 0.5f), (LONG)(y1 * screenH + 0.5f) };
	if (r.right > (LONG)screenW) r.right = screenW;
	if (r.bottom > (LONG)screenH) r.bottom = screenH;
	if (r.left < 0) r.left = 0;
	if (r.top < 0) r.top = 0;
	if (r.left >= r.right || r.top >= r.bottom)
		return D3D_OK;
	IDirect3DDevice9_SetScissorRect(d, &r);
	return drawAny(d, a);
}

/* a part of it without the holes, in the size s around the corner ax, ay */
static void parts(IDirect3DDevice9 *d, const Any *a, Box b, const Box *hole, u32 n, float s, float ax, float ay)
{
	for (; n; n--, hole++) {
		Box q;
		if (hole->x0 >= b.x1 || hole->x1 <= b.x0 || hole->y0 >= b.y1 || hole->y1 <= b.y0)
			continue;
		q = b; q.y1 = hole->y0; if (q.y1 > q.y0) { parts(d, a, q, hole + 1, n - 1, s, ax, ay); b.y0 = q.y1; }
		q = b; q.y0 = hole->y1; if (q.y1 > q.y0) { parts(d, a, q, hole + 1, n - 1, s, ax, ay); b.y1 = q.y0; }
		q = b; q.x1 = hole->x0; if (q.x1 > q.x0) parts(d, a, q, hole + 1, n - 1, s, ax, ay);
		q = b; q.x0 = hole->x1; if (q.x1 > q.x0) parts(d, a, q, hole + 1, n - 1, s, ax, ay);
		return;
	}
	part(d, a, ax + s * (b.x0 - ax), ay + s * (b.y0 - ay), ax + s * (b.x1 - ax), ay + s * (b.y1 - ay));
}

/* in place of a draw; 0 when it is to be drawn as always */
static int hudDrawn(IDirect3DDevice9 *d, const Any *a, HRESULT *r)
{
	static const float top = 0.44f, low = 0.54f;
	static const float one[16] = { 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1 };
	float s = hudSize, l, h, m[16];
	int k, placed = placedNow();
	u32 i;
	const float *by = placed ? one : now.m;
	IDirect3DVertexShader9 *move = NULL;
	D3DVIEWPORT9 v, w;
	Box held[7]; /* what keeps its place: the middle, its sides, and boxes with text */
	if (!hudNow || (!hudGone && s == 1) || !now.onBack || !now.done || !(now.flat || now.rhw) || (now.before < SCENE && now.deep < SCENE))
		return 0;
	if (hudGone) {
		*r = D3D_OK;
		if (now.rhw)
			return 1;
		if (whole(d, a, by))
			return 0;
		if (panelsN) { /* what a sign says is not a part of the display */
			IDirect3DDevice9_SetRenderState(d, D3DRS_SCISSORTESTENABLE, 1);
			for (i = 0; i < panelsN; i++)
				parts(d, a, panels[i], panels, i, 1, 0, 0);
			IDirect3DDevice9_SetRenderState(d, D3DRS_SCISSORTESTENABLE, 0);
		}
		return 1;
	}
	if (now.rhw) {
		static int told;
		if (!told) {
			told = 1;
			say("display: some of it is drawn in another way and keeps its size");
		}
		return 0;
	}
	if (!screenW || !screenH || FAILED(IDirect3DDevice9_GetViewport(d, &v)) || v.X || v.Y || v.Width != screenW || v.Height != screenH || whole(d, a, by))
		return 0;
	if (s > 1 && placed && !(move = mover(d)))
		return 0;
	bands(&l, &h);
	held[0].x0 = l; held[0].y0 = 0; held[0].x1 = h; held[0].y1 = 1;
	held[1].x0 = 0; held[1].y0 = top; held[1].x1 = l; held[1].y1 = low;
	held[2].x0 = h; held[2].y0 = top; held[2].x1 = 1; held[2].y1 = low;
	memcpy(held + 3, panels, panelsN * sizeof panels[0]);
	IDirect3DDevice9_SetRenderState(d, D3DRS_SCISSORTESTENABLE, 1);
	*r = part(d, a, l, 0, h, 1);
	for (i = 1; i < 3 + panelsN; i++)
		parts(d, a, held[i], held, i, 1, 0, 0);
	for (i = 0; i < 4; i++) {
		float ax = i & 1 ? 1 : -1, ay = i & 2 ? -1 : 1; /* the corner */
		Box b = { i & 1 ? h : 0, i & 2 ? low : 0, i & 1 ? 1 : l, i & 2 ? 1 : top };
		if (s < 1) { /* a smaller picture in the corner; this holds for whatever is drawn, in any way */
			w = v;
			w.Width = (DWORD)(screenW * s + 0.5f);
			w.Height = (DWORD)(screenH * s + 0.5f);
			w.X = i & 1 ? screenW - w.Width : 0;
			w.Y = i & 2 ? screenH - w.Height : 0;
			IDirect3DDevice9_SetViewport(d, &w);
		} else { /* a larger one would reach over the edge, which is not allowed */
			memcpy(m, by, sizeof m);
			for (k = 0; k < 4; k++) {
				m[k] = s * m[k] + (1 - s) * ax * m[12 + k];
				m[4 + k] = s * m[4 + k] + (1 - s) * ay * m[12 + k];
			}
			if (move)
				IDirect3DDevice9_SetVertexShader(d, move);
			IDirect3DDevice9_SetVertexShaderConstantF(d, 3, m, 4);
		}
		parts(d, a, b, panels, panelsN, s, i & 1 ? 1 : 0, i & 2 ? 1 : 0);
	}
	if (s < 1)
		IDirect3DDevice9_SetViewport(d, &v);
	else
		IDirect3DDevice9_SetVertexShaderConstantF(d, 3, now.m, 4);
	if (move)
		IDirect3DDevice9_SetVertexShader(d, setVs);
	IDirect3DDevice9_SetRenderState(d, D3DRS_SCISSORTESTENABLE, 0);
	return 1;
}

static void eachPicture(DWORD tick)
{
	char old[sizeof zone];
	if (frames == 1)
		watchCrashes(); /* once more, for whatever came in between */
	if (frames == 1 || (int)(tick - zoneLook) >= 0) {
		zoneLook = tick + 500;
		memcpy(old, zone, sizeof old);
		if (lstrcmpA(zoneAt(12, zone), old)) {
			memset(lamp, 0, sizeof lamp); /* another level, another sky */
			search.frame = search.tries = 0;
			if (debugOn)
				say("level: %s", zone[0] ? zone : "none");
		}
	}
	if (debugOn)
		debugKeys();
	findPanels();
	hudLook(tick);
}

/* ------------------------------------------ the objects the game is given */
/* A stand-in has its table first and the real object second. A method that is
   not looked at here puts the real object in place of the stand-in and jumps. */
__asm__(".text\n"
        ".altmacro\n.macro pass n\n .p2align 5\n"
        " movl 4(%esp),%eax\n movl 4(%eax),%eax\n movl %eax,4(%esp)\n movl (%eax),%eax\n jmp *(4*\\n)(%eax)\n"
        ".endm\n"
        ".p2align 5\n_passOn:\n"
        ".set i,0\n.rept 119\n pass %i\n .set i,i+1\n.endr\n"
        ".noaltmacro\n.p2align 5\n_passEnd:\n");
extern char passOn[] __asm__("_passOn"), passEnd[] __asm__("_passEnd");

static void **table(u32 n)
{
	void **t = get(n * sizeof(void *));
	u32 i, size = (u32)(passEnd - passOn) / 119;
	for (i = 0; t && i < n; i++)
		t[i] = passOn + i * size;
	return t;
}
#define DEV(p) ((IDirect3DDevice9 *)((Stand *)(p))->real)

static HRESULT WINAPI same(Stand *s, const GUID *id, void **out)
{
	HRESULT r = IUnknown_QueryInterface((IUnknown *)s->real, id, out);
	if (SUCCEEDED(r) && out && *out == s->real) { /* the count went up on the real one */
		IUnknown_Release((IUnknown *)s->real);
		InterlockedIncrement(&s->refs);
		*out = s;
	}
	return r;
}
static ULONG WINAPI addRef(Stand *s) { return InterlockedIncrement(&s->refs); }

static ULONG WINAPI devRelease(Stand *s)
{
	LONG n = InterlockedDecrement(&s->refs);
	if (n)
		return n;
	allGone();
	IDirect3DDevice9_Release(DEV(s));
	drop(s);
	return 0;
}
/* the depth buffer: tells the game the format it asked for */
static ULONG WINAPI depthRelease(Stand *s)
{
	LONG n = InterlockedDecrement(&s->refs);
	if (n)
		return n;
	if (depthStand == s) {
		depthStand = NULL;
		IDirect3DTexture9_Release(depthTex);
		depthTex = NULL;
	}
	IDirect3DSurface9_Release((IDirect3DSurface9 *)s->real);
	drop(s);
	return 0;
}
static HRESULT WINAPI depthDesc(Stand *s, D3DSURFACE_DESC *d)
{
	HRESULT r = IDirect3DSurface9_GetDesc((IDirect3DSurface9 *)s->real, d);
	if (SUCCEEDED(r))
		d->Format = depthAsked;
	return r;
}
static HRESULT WINAPI devDepth(Stand *s, UINT w, UINT h, D3DFORMAT f, D3DMULTISAMPLE_TYPE m, DWORD q, BOOL dis, IDirect3DSurface9 **out, HANDLE *x)
{
	static void **vt;
	IDirect3DSurface9 *r = NULL;
	Stand *n;
	if (!wantDepth || !out || depthStand || w != screenW || h != screenH)
		goto plain;
	multisampled = m != D3DMULTISAMPLE_NONE;
	if (multisampled || (!vt && (vt = table(17)) == NULL))
		goto plain;
	vt[0] = same; vt[1] = addRef; vt[2] = depthRelease; vt[12] = depthDesc;
	if (FAILED(IDirect3DDevice9_CreateTexture(DEV(s), w, h, 1, D3DUSAGE_DEPTHSTENCIL, INTZ, D3DPOOL_DEFAULT, &depthTex, NULL))) {
		depthTex = NULL;
		say("depth: not available on this graphics card");
		goto plain;
	}
	if (FAILED(IDirect3DTexture9_GetSurfaceLevel(depthTex, 0, &r)) || (n = get(sizeof *n)) == NULL) {
		if (r)
			IDirect3DSurface9_Release(r);
		IDirect3DTexture9_Release(depthTex);
		depthTex = NULL;
		goto plain;
	}
	n->vt = vt; n->real = r; n->refs = 1; n->parent = s;
	depthStand = n;
	depthAsked = f;
	*out = (IDirect3DSurface9 *)n;
	say("depth: ready, %u by %u", w, h);
	return D3D_OK;
plain:
	return IDirect3DDevice9_CreateDepthStencilSurface(DEV(s), w, h, f, m, q, dis, out, x);
}
static HRESULT WINAPI devSetDepth(Stand *s, IDirect3DSurface9 *t)
{
	if (t && t == (IDirect3DSurface9 *)depthStand)
		t = depthStand->real;
	return IDirect3DDevice9_SetDepthStencilSurface(DEV(s), t);
}
static HRESULT WINAPI devGetDepth(Stand *s, IDirect3DSurface9 **t)
{
	HRESULT r = IDirect3DDevice9_GetDepthStencilSurface(DEV(s), t);
	if (SUCCEEDED(r) && t && depthStand && *t == depthStand->real) {
		IDirect3DSurface9_Release((IDirect3DSurface9 *)depthStand->real);
		InterlockedIncrement(&depthStand->refs);
		*t = (IDirect3DSurface9 *)depthStand;
	}
	return r;
}
static HRESULT WINAPI devTarget(Stand *s, DWORD i, IDirect3DSurface9 *t)
{
	HRESULT r = IDirect3DDevice9_SetRenderTarget(DEV(s), i, t);
	IDirect3DSurface9 *b = NULL;
	if (!i && SUCCEEDED(r) && SUCCEEDED(IDirect3DDevice9_GetBackBuffer(DEV(s), 0, 0, D3DBACKBUFFER_TYPE_MONO, &b))) {
		now.onBack = b == t;
		IDirect3DSurface9_Release(b);
	}
	return r;
}
static HRESULT WINAPI devBegin(Stand *s)
{
	HRESULT r = IDirect3DDevice9_BeginScene(DEV(s));
	if (SUCCEEDED(r))
		now.inScene = 1;
	return r;
}
static HRESULT WINAPI devEnd(Stand *s)
{
	now.inScene = 0;
	return IDirect3DDevice9_EndScene(DEV(s));
}
static HRESULT WINAPI devClear(Stand *s, DWORD n, const D3DRECT *r, DWORD what, D3DCOLOR c, float z, DWORD st)
{
	beforeClear(DEV(s), n, what);
	return IDirect3DDevice9_Clear(DEV(s), n, r, what, c, z, st);
}
static HRESULT WINAPI devConst(Stand *s, UINT at, const float *v, UINT n)
{
	if (v && at <= 3 && at + n >= 7) {
		memcpy(now.m, v + (3 - at) * 4, sizeof now.m);
		now.flat = now.m[12] * now.m[12] + now.m[13] * now.m[13] + now.m[14] * now.m[14] < 1e-12f;
	}
	return IDirect3DDevice9_SetVertexShaderConstantF(DEV(s), at, v, n);
}
static HRESULT WINAPI devFVF(Stand *s, DWORD f)
{
	now.rhw = (f & D3DFVF_POSITION_MASK) == D3DFVF_XYZRHW;
	gameFvf = f;
	return IDirect3DDevice9_SetFVF(DEV(s), f);
}
static HRESULT WINAPI devDecl(Stand *s, IDirect3DVertexDeclaration9 *v)
{
	now.rhw = 0;
	gameFvf = 0;
	return IDirect3DDevice9_SetVertexDeclaration(DEV(s), v);
}
static HRESULT WINAPI devStream(Stand *s, UINT n, IDirect3DVertexBuffer9 *b, UINT at, UINT size)
{
	if (!n)
		streams++;
	return IDirect3DDevice9_SetStreamSource(DEV(s), n, b, at, size);
}
static HRESULT WINAPI devPrim(Stand *s, D3DPRIMITIVETYPE t, UINT a, UINT n)
{
	Drawn g = { 0, t, 0, 0, 0, a, n };
	HRESULT r;
	int quiet;
	beforeDraw(DEV(s));
	if (hudNow) {
		Any a = { .g = g };
		if (hudDrawn(DEV(s), &a, &r))
			return r;
	}
	quiet = skyDrawn(DEV(s), &g);
	shineDrawn(DEV(s), &g);
	if (!waterDrawn(DEV(s), &g, &r))
		r = IDirect3DDevice9_DrawPrimitive(DEV(s), t, a, n);
	if (quiet)
		IDirect3DDevice9_SetRenderState(DEV(s), D3DRS_ZWRITEENABLE, 1);
	return r;
}
static HRESULT WINAPI devIndexed(Stand *s, D3DPRIMITIVETYPE t, INT b, UINT m, UINT v, UINT a, UINT n)
{
	Drawn g = { 1, t, b, m, v, a, n };
	HRESULT r;
	int quiet;
	beforeDraw(DEV(s));
	if (hudNow) {
		Any a = { .g = g };
		if (hudDrawn(DEV(s), &a, &r))
			return r;
	}
	quiet = skyDrawn(DEV(s), &g);
	shineDrawn(DEV(s), &g);
	if (!waterDrawn(DEV(s), &g, &r))
		r = IDirect3DDevice9_DrawIndexedPrimitive(DEV(s), t, b, m, v, a, n);
	if (quiet)
		IDirect3DDevice9_SetRenderState(DEV(s), D3DRS_ZWRITEENABLE, 1);
	return r;
}
/* A new shader can lie where one that is gone was. */
static HRESULT WINAPI devMakeVs(Stand *s, const DWORD *code, IDirect3DVertexShader9 **out)
{
	HRESULT r = IDirect3DDevice9_CreateVertexShader(DEV(s), code, out);
	u32 i;
	int tint;
	if (FAILED(r) || !out || !code)
		return r;
	for (i = 0; i < shineVsN; i++)
		if (shineVs[i].old == *out) {
			if (shineVs[i].with)
				IDirect3DVertexShader9_Release(shineVs[i].with);
			shineVs[i] = shineVs[--shineVsN];
			break;
		}
	for (i = 0; i < placedVsN; i++)
		if (placedVs[i] == *out) {
			placedVs[i] = placedVs[--placedVsN];
			break;
		}
	if (placedVsN < 32 && isPlaced(code))
		placedVs[placedVsN++] = *out;
	for (i = 0; i < waterVsN; i++)
		if (waterVs[i].old == *out) {
			waterVs[i] = waterVs[--waterVsN];
			break;
		}
	if (waterVsN < sizeof waterVs / sizeof waterVs[0] && (tint = tintOf(code)) >= 0) {
		waterVs[waterVsN].old = *out;
		waterVs[waterVsN++].tint = tint;
	}
	return r;
}
static HRESULT WINAPI devMakePs(Stand *s, const DWORD *code, IDirect3DPixelShader9 **out)
{
	HRESULT r = IDirect3DDevice9_CreatePixelShader(DEV(s), code, out);
	u32 i;
	pace.shaders++;
	if (FAILED(r) || !out || !code)
		return r;
	for (i = 0; i < 8; i++)
		if (waterOld[i] == *out)
			waterOld[i] = NULL;
	if (isWater(code))
		for (i = 0; i < 8; i++)
			if (!waterOld[i]) {
				waterOld[i] = *out;
				say("the game made its water shader (%d)", isWater(code));
				break;
			}
	return r;
}
static HRESULT WINAPI devSetVs(Stand *s, IDirect3DVertexShader9 *v)
{
	setVs = v;
	return IDirect3DDevice9_SetVertexShader(DEV(s), v);
}
static HRESULT WINAPI devSetPs(Stand *s, IDirect3DPixelShader9 *p)
{
	setPs = p;
	return IDirect3DDevice9_SetPixelShader(DEV(s), p);
}
static HRESULT WINAPI devPrimUP(Stand *s, D3DPRIMITIVETYPE t, UINT n, const void *v, UINT z)
{
	Any a = { { 0, t, 0, 0, 0, 0, n }, v, NULL, z, 0 };
	HRESULT r;
	beforeDraw(DEV(s));
	return hudNow && v && hudDrawn(DEV(s), &a, &r) ? r : IDirect3DDevice9_DrawPrimitiveUP(DEV(s), t, n, v, z);
}
static HRESULT WINAPI devIndexedUP(Stand *s, D3DPRIMITIVETYPE t, UINT m, UINT v, UINT n, const void *i, D3DFORMAT f, const void *d, UINT z)
{
	Any a = { { 1, t, 0, m, v, 0, n }, d, i, z, f };
	HRESULT r;
	beforeDraw(DEV(s));
	return hudNow && d && hudDrawn(DEV(s), &a, &r) ? r : IDirect3DDevice9_DrawIndexedPrimitiveUP(DEV(s), t, m, v, n, i, f, d, z);
}
static HRESULT WINAPI devGetD3D(Stand *s, void **out)
{
	if (!out)
		return D3DERR_INVALIDCALL;
	*out = s->parent;
	((IUnknown *)s->parent)->lpVtbl->AddRef((IUnknown *)s->parent);
	return D3D_OK;
}
static HRESULT WINAPI devReset(Stand *s, D3DPRESENT_PARAMETERS *p)
{
	HRESULT r;
	noTargets();
	broken = waterBroken = 0;
	setVs = NULL;
	setPs = NULL;
	r = IDirect3DDevice9_Reset(DEV(s), p);
	if (SUCCEEDED(r) && p) {
		screenW = p->BackBufferWidth;
		screenH = p->BackBufferHeight;
		now.onBack = 1;
		memset(&fxTime, 0, sizeof fxTime); /* the depth may be there now, or gone */
	}
	return r;
}
/* tenths of a millisecond */
static int tenths(double ms) { return ms > 99999 ? 999990 : (int)(ms * 10); }
static void paceDone(u32 things, u32 sea, u32 scenes, int looked)
{
	LONGLONG t = ticks();
	double ms = (double)(t - pace.last) * pace.each;
	int wet = sea != 0;
	if (pace.last && ms > 0 && ms < 1000 && things >= SCENE) {
		if (pace.round > 200 && ms > 18 && ms > 1.7 * pace.usual) {
			pace.slow++;
			if (pace.said < 80 && frames - pace.saidAt > 20) {
				pace.said++;
				pace.saidAt = frames;
				say("slow picture %u: %d instead of %d (tenths of a ms), %d in this layer, %d until it was taken; %u things, sea %u (%u copies), new textures %u, new shaders %u%s", frames,
				    tenths(ms), tenths(pace.usual), tenths(pace.ours), tenths(pace.waits), things, sea, scenes, pace.textures, pace.shaders, looked ? ", sun looked for" : "");
			}
		}
		pace.usual += ((ms < 3 * pace.usual || pace.round < 200 ? ms : 3 * pace.usual) - pace.usual) * (pace.round < 200 ? 0.1 : 0.02);
		pace.sea[wet] += ms;
		pace.n[wet]++;
		if (++pace.round % 3600 == 0 && pace.round <= 3600 * 30) {
			say("3600 pictures: %d with water in view and %d without (tenths of a ms), %u of them slow", pace.n[1] ? tenths(pace.sea[1] / pace.n[1]) : 0, pace.n[0] ? tenths(pace.sea[0] / pace.n[0]) : 0, pace.slow);
			pace.sea[0] = pace.sea[1] = 0;
			pace.n[0] = pace.n[1] = pace.slow = 0;
		}
	}
	pace.last = t;
	pace.ours = 0;
	pace.scenes = pace.textures = pace.shaders = 0;
}
static HRESULT WINAPI devPresent(Stand *s, const RECT *a, const RECT *b, HWND w, const RGNDATA *r)
{
	u32 things = now.deep, sea = pouredIn == frames + 1 ? pouredN : 0;
	double ours = pace.ours;
	LONGLONG t;
	HRESULT hr;
	if (!pace.each) {
		LARGE_INTEGER f;
		pace.each = QueryPerformanceFrequency(&f) && f.QuadPart ? 1000.0 / (double)f.QuadPart : 1;
	}
	t = ticks();
	beforeShow(DEV(s));
	eachPicture(GetTickCount());
	pace.ours = ours;
	paceAdd(t);
	t = ticks();
	hr = IDirect3DDevice9_Present(DEV(s), a, b, w, r);
	pace.waits = (double)(ticks() - t) * pace.each;
	paceDone(things, sea, pace.scenes, search.tries && search.asked + 1 == frames);
	return hr;
}
static HRESULT WINAPI devTexture(Stand *s, UINT w, UINT h, UINT l, DWORD u, D3DFORMAT f, D3DPOOL p, IDirect3DTexture9 **t, HANDLE *x)
{
	HRESULT r = IDirect3DDevice9_CreateTexture(DEV(s), w, h, l, u, f, p, t, x);
	pace.textures++;
	if (SUCCEEDED(r) && t)
		forget(*t);
	return r;
}
static HRESULT WINAPI devVolume(Stand *s, UINT w, UINT h, UINT d, UINT l, DWORD u, D3DFORMAT f, D3DPOOL p, IDirect3DVolumeTexture9 **t, HANDLE *x)
{
	HRESULT r = IDirect3DDevice9_CreateVolumeTexture(DEV(s), w, h, d, l, u, f, p, t, x);
	if (SUCCEEDED(r) && t)
		forget(*t);
	return r;
}
static HRESULT WINAPI devCube(Stand *s, UINT e, UINT l, DWORD u, D3DFORMAT f, D3DPOOL p, IDirect3DCubeTexture9 **t, HANDLE *x)
{
	HRESULT r = IDirect3DDevice9_CreateCubeTexture(DEV(s), e, l, u, f, p, t, x);
	if (SUCCEEDED(r) && t)
		forget(*t);
	return r;
}
static HRESULT WINAPI devSetTexture(Stand *s, DWORD stage, IDirect3DBaseTexture9 *t)
{
	u32 part = SKY_NONE;
	if (t)
		t = swap(DEV(s), t, &part);
	if (stage < 4) {
		skyAt[stage] = part >= SHINE ? SKY_NONE : part;
		shineAt[stage] = part == SHINE;
	}
	return IDirect3DDevice9_SetTexture(DEV(s), stage, t);
}

static HRESULT WINAPI d3dCreate(Stand *s, UINT a, D3DDEVTYPE t, HWND w, DWORD f, D3DPRESENT_PARAMETERS *p, IDirect3DDevice9 **out)
{
	static void **vt;
	Stand *d;
	HRESULT r = IDirect3D9_CreateDevice((IDirect3D9 *)s->real, a, t, w, f, p, out);
	say("device made: %08x", r);
	if (FAILED(r) || !out || !*out)
		return r;
	if (!vt) {
		if ((vt = table(119)) == NULL)
			return r;
		vt[0] = same; vt[1] = addRef; vt[2] = devRelease; vt[6] = devGetD3D; vt[16] = devReset; vt[17] = devPresent;
		vt[29] = devDepth; vt[37] = devTarget; vt[39] = devSetDepth; vt[40] = devGetDepth; vt[41] = devBegin; vt[42] = devEnd; vt[43] = devClear;
		vt[81] = devPrim; vt[82] = devIndexed; vt[83] = devPrimUP; vt[84] = devIndexedUP; vt[87] = devDecl; vt[89] = devFVF; vt[94] = devConst; vt[100] = devStream;
		vt[23] = devTexture; vt[24] = devVolume; vt[25] = devCube; vt[65] = devSetTexture;
		vt[91] = devMakeVs; vt[92] = devSetVs; vt[106] = devMakePs; vt[107] = devSetPs;
	}
	screenW = p->BackBufferWidth;
	screenH = p->BackBufferHeight;
	if ((d = get(sizeof *d)) != NULL) {
		d->vt = vt; d->real = *out; d->refs = 1; d->parent = s;
		*out = (IDirect3DDevice9 *)d;
	}
	return r;
}
/* Without the depth buffer of anti-aliasing the depth can be read. The game
   asks here first, and does without when the answer is no. */
static HRESULT WINAPI d3dSamples(Stand *s, UINT a, D3DDEVTYPE t, D3DFORMAT f, BOOL w, D3DMULTISAMPLE_TYPE m, DWORD *q)
{
	if (wantDepth && m != D3DMULTISAMPLE_NONE)
		return D3DERR_NOTAVAILABLE;
	return IDirect3D9_CheckDeviceMultiSampleType((IDirect3D9 *)s->real, a, t, f, w, m, q);
}
static ULONG WINAPI d3dRelease(Stand *s)
{
	LONG n = InterlockedDecrement(&s->refs);
	if (n)
		return n;
	IDirect3D9_Release((IDirect3D9 *)s->real);
	drop(s);
	return 0;
}

/* ------------------------------------------------------------- the DLL */
static HMODULE real;
static FARPROC of(const char *name)
{
	char p[MAX_PATH + 16];
	UINT n;
	if (!real) {
		n = GetSystemDirectoryA(p, MAX_PATH);
		if (!n || n > MAX_PATH)
			return NULL;
		lstrcatA(p, "\\d3d9.dll");
		real = LoadLibraryA(p);
	}
	return real ? GetProcAddress(real, name) : NULL;
}

API IDirect3D9 *WINAPI Direct3DCreate9(UINT v)
{
	static void **vt;
	IDirect3D9 *(WINAPI *f)(UINT) = (void *)of("Direct3DCreate9");
	IDirect3D9 *d = f ? f(v) : NULL;
	Stand *s;
	char p[MAX_PATH * 2];
	DWORD n = 0;
	char *b;
	if (!d)
		return NULL;
	if (!started) {
		started = GetTickCount();
		path(p, "log.txt");
		logFile = CreateFileA(p, GENERIC_WRITE, FILE_SHARE_READ, NULL, CREATE_ALWAYS, 0, NULL);
		path(p, "seen.bin");
		seenFile = CreateFileA(p, GENERIC_WRITE, FILE_SHARE_READ, NULL, CREATE_ALWAYS, 0, NULL);
		b = readAll("textures.idx", &n);
		if (b && n >= 8 && *(u32 *)b == 0x31545848 && ((u32 *)b)[1] <= (n - 8) / 16) {
			known = (Known *)(b + 8);
			knownN = ((u32 *)b)[1];
		}
		b = readAll("sky.idx", &n);
		if (b && n >= 8 && *(u32 *)b == 0x31545848 && ((u32 *)b)[1] <= (n - 8) / 16) {
			sky = (Known *)(b + 8);
			skyN = ((u32 *)b)[1];
		}
		say("Hexam Editor runtime 30, %u textures to replace", knownN);
		exe = GetModuleHandleA(NULL);
		if ((b = readAll("debug.txt", NULL)) != NULL) {
			debugOn = 1;
			drop(b);
			say("debug: F5 free camera, F6 note the place, F7 speed, F8 pause, F11 wireframe");
		}
		watchCrashes();
		if ((b = readAll("effects.txt", NULL)) != NULL) {
			char *l;
			int tabs = 0;
			for (l = b; *l && !wantDepth; l++) {
				tabs = *l == '\n' ? 0 : tabs + (*l == '\t');
				wantDepth = tabs == 2 && *l == 'd';
			}
			drop(b);
		}
	}
	if (!vt) {
		if ((vt = table(17)) == NULL)
			return d;
		vt[0] = same; vt[1] = addRef; vt[2] = d3dRelease; vt[11] = d3dSamples; vt[16] = d3dCreate;
	}
	if ((s = get(sizeof *s)) == NULL)
		return d;
	s->vt = vt; s->real = d; s->refs = 1;
	return (IDirect3D9 *)s;
}
API HRESULT WINAPI Direct3DCreate9Ex(UINT v, IDirect3D9Ex **out)
{
	HRESULT(WINAPI *f)(UINT, IDirect3D9Ex **) = (void *)of("Direct3DCreate9Ex");
	return f ? f(v, out) : D3DERR_NOTAVAILABLE;
}
API int WINAPI D3DPERF_BeginEvent(D3DCOLOR c, LPCWSTR n) { (void)c; (void)n; return -1; }
API int WINAPI D3DPERF_EndEvent(void) { return -1; }
API DWORD WINAPI D3DPERF_GetStatus(void) { return 0; }
API BOOL WINAPI D3DPERF_QueryRepeatFrame(void) { return FALSE; }
API void WINAPI D3DPERF_SetMarker(D3DCOLOR c, LPCWSTR n) { (void)c; (void)n; }
API void WINAPI D3DPERF_SetOptions(DWORD o) { (void)o; }
API void WINAPI D3DPERF_SetRegion(D3DCOLOR c, LPCWSTR n) { (void)c; (void)n; }

BOOL WINAPI DllMain(HINSTANCE h, DWORD why, void *x)
{
	(void)x;
	if (why == DLL_PROCESS_ATTACH) {
		int i;
		DisableThreadLibraryCalls(h);
		InitializeCriticalSection(&cs);
		i = GetModuleFileNameA(h, dir, MAX_PATH);
		while (i > 0 && dir[i - 1] != '\\')
			i--;
		dir[i] = 0;
		lstrcatA(dir, "SudekiMods\\runtime\\");
	} else if (why == DLL_PROCESS_DETACH)
		say("the game ended");
	return TRUE;
}
