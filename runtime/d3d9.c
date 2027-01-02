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
     left in the program: F5 free camera, F6 a menu that says where one is, F7 speed,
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
enum { SKY_NONE, SKY_PART, SKY_STAR, SKY_SUN, SKY_MOON, SKY_GLOW, SHINE, LEAF, LOW, SNOW, SKY_DARK = 0x100, SKY_BRIGHT = 0x200 }; /* the last two are added to a part of a sky, and say in which world that is */
 /* a glow is a sun whose picture other things use too */
static Known *sky;
static u32 skyN;

/* One slot for each texture address. A new texture at the address clears it. */
typedef struct { void *tex; IDirect3DTexture9 *repl; DWORD next; u32 tries, sky, key[3]; } Slot;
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

static struct { void *t; u32 what; } leafMate[32]; /* pictures that come with those of leaves, see mateOf */
static u32 leafMateN;
static struct { void *t; u32 n, last, shown, told; } hole[96]; /* pictures with holes that a lamp sees, see mateOf */
static u32 holeN;
static void forget(void *t)
{
	Slot *s;
	u32 i;
	for (i = 0; i < leafMateN; i++) /* another one at the same place */
		if (leafMate[i].t == t)
			leafMate[i].t = NULL;
	for (i = 0; i < holeN; i++)
		if (hole[i].t == t)
			hole[i].t = NULL;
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
	/* The game asks for DXT4 where it has DXT5, and for DXT2. The pixels are the same. */
	case D3DFMT_DXT2: case D3DFMT_DXT3: case D3DFMT_DXT4: case D3DFMT_DXT5: *bytes = (w + 3) / 4 * 16; *rows = (h + 3) / 4; return 1;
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

static IDirect3DTexture9 *loadDDS(IDirect3DDevice9 *dev, const char *name)
{
	DWORD n = 0;
	u32 *h, w, ht, mips, i, o = 128;
	char *b;
	D3DFORMAT f;
	IDirect3DTexture9 *t = NULL;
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
	char name[64];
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
	for (i = 0; i < 3; i++)
		s->key[i] = k[i];
	if (seenFile != INVALID_HANDLE_VALUE)
		WriteFile(seenFile, k, 16, &n, NULL);
	for (i = 0; i < skyN; i++)
		if (sky[i].a == k[0] && sky[i].b == k[1] && sky[i].size == k[2])
			/* Parts of the sky in these were not known for long, and where the
			   rays come from was settled without them. It stays that way. */
			s->sky = (d.Format == D3DFMT_DXT2 || d.Format == D3DFMT_DXT4) && (sky[i].id & 0xff) < SHINE ? sky[i].id & ~0xffu : sky[i].id;
	for (i = 0; i < knownN; i++)
		if (known[i].a == k[0] && known[i].b == k[1] && known[i].size == k[2]) {
			s->tries = 3;
			wsprintfA(name, "textures\\%08x.dds", known[i].id);
			r = loadDDS(dev, name);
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

static u32 windN, swarmN;             /* leaves move, and swarms of the mods */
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

static IDirect3DPixelShader9 *printPaint; /* footprints, see steps.h */
static IDirect3DTexture9 *printSoles; /* pictures of the soles side by side, or NULL */
static u32 solesN;
enum { G_MOST, G_SIZE, G_DEEP, G_STAY, G_LIGHT, G_NUMBERS };
static float printAt[G_NUMBERS];
static void camera(void)
{
	const float *m = now.m, *z = m + 8, *w = m + 12;
	float ww = w[0] * w[0] + w[1] * w[1] + w[2] * w[2], a, b, x, y, mm, nn, o, q;
	if (!(ww > 1e-12f))
		return;
	upwards(m, w, root(ww));
	if (lightN || swarmN || windN || printPaint)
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
#define MAXFX 24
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
static u32 skyAt[4], skyWorld[4], snowAt[4], inMask[2], skyDraw, skySeen, skyFirst, skyWas, maskBroken; /* draws are counted; first of this picture and of the one before */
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
static IDirect3DPixelShader9 *trailMix;
static IDirect3DPixelShader9 *water, *flatten;
static IDirect3DTexture9 *deep;       /* how far away everything behind the water is */
static u32 deepIn;                    /* the picture in which that was taken */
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
static int trailTried;
/* leaves that move, and swarms: see there */
#define SWARMS 24
static u32 windVsN, leafAt[4];        /* 0, or LEAF, or LOW for what grows on the ground and on walls, which moves less */
static u32 leafStream;
static IDirect3DBaseTexture9 *leafUnder;      /* what the game has at the first stage */
static u32 lampW, lampH;              /* size of the picture that a lamp sees */
static float windAt[6];               /* strength, speed, flutter, gusts, direction, what is left of it inside */
static struct { IDirect3DVertexShader9 *old, *with; } windVs[512];
#define SWARM_MOST 64
enum { S_COUNT, S_SIZE, S_SPEED, S_RADIUS, S_LOW, S_HIGH, S_WORLD, S_INDOORS, S_FLAP, S_FRONT, S_BACK, S_SWING, S_RAISE, S_FLUTTER,
	S_BIRDS, S_SHY, S_AWAY, S_STAY, S_FLOCK, S_WALK, S_SORTS, S_JUMP, S_LAND, S_FOLD, S_NUMBERS };
#define BIRD_MOST 24
typedef struct { float at[3], way[3], to[3], next, beat, rest, seed, in; int home;
	int mode, plant, low; float spot[3], up[3], head[3], off[3], t, wish, sat, lay;
	float safe[3], look, ask, lost; } Fly; /* mode: it flies, is about to land, or sits */
static struct { IDirect3DPixelShader9 *paint; IDirect3DTexture9 *wings; u32 kinds; int whole; float n[S_NUMBERS]; char title[64], zones[192]; float shown; int told; } swarm[SWARMS];
static Fly flies[SWARMS][SWARM_MOST];
static u32 darkSky, brightSky;        /* the pictures in which such a sky was last seen */
static IDirect3DVertexShader9 *swarmVs;
static int trailCan;                  /* there may be such a way: where the display begins has to be known by then */
static void *inGame(const char *name);
#define BUSY (sceneN || water || hudOn || trailCan || windN || swarmN || printPaint)

/* Armour and weapons. What the makers of the game wanted to shine has a map
   that says how much. A thing that is drawn with one is drawn once more, into
   a picture of its own that takes the shine and the distance. The distance comes
   from a copy of the game's vertex shader that passes its place on as well. */
static IDirect3DTexture9 *metal;
static IDirect3DPixelShader9 *shiner[4]; /* for each stage the map can be at */
static int shineAt[4], metalFresh, metalBroken;
static struct { IDirect3DVertexShader9 *old, *with; } shineVs[512];
static u32 shineVsN;

/* The compiler of d3dx9 can work for ever on some shaders. It works on a thread
   of its own, so that the game goes on without such a shader, and the next time
   it is not tried again until its text is another one or the mods are applied. */
#define TOO_LONG 30000
typedef struct { Compile f; char *src, entry[16], profile[16]; u32 n; DWORD flags; ID3DBlob *code, *err; HRESULT r; } Job;

static DWORD WINAPI compiling(void *p)
{
	Job *j = p;
	j->r = j->f(j->src, j->n, NULL, NULL, j->entry, j->profile, j->flags, &j->code, &j->err, NULL);
	return 0;
}

static HRESULT compileSoon(Compile f, const char *src, u32 n, const char *entry, const char *profile, DWORD flags, ID3DBlob **code, ID3DBlob **err, int *late)
{
	Job *j = get(sizeof *j);
	HANDLE t;
	HRESULT r;
	if (j && (j->src = get(n + 1)) != NULL) {
		j->f = f;
		j->n = n;
		j->flags = flags;
		j->r = E_FAIL;
		memcpy(j->src, src, n);
		lstrcpynA(j->entry, entry, sizeof j->entry);
		lstrcpynA(j->profile, profile, sizeof j->profile);
		t = CreateThread(NULL, 0, compiling, j, 0, NULL);
		if (t) {
			if (WaitForSingleObject(t, TOO_LONG) != WAIT_OBJECT_0) { /* what it uses stays */
				SetThreadPriority(t, THREAD_PRIORITY_IDLE);
				CloseHandle(t);
				*late = 1;
				return E_FAIL;
			}
			CloseHandle(t);
			r = j->r;
			*code = j->code;
			*err = j->err;
			drop(j->src);
			drop(j);
			return r;
		}
		drop(j->src);
	}
	drop(j);
	return f(src, n, NULL, NULL, entry, profile, flags, code, err, NULL);
}

/* the sums of the shaders that took too long, in runtime\\slow.txt, one a line */
static int slowOne(const char *src, u32 n, int add)
{
	char p[MAX_PATH * 2], key[12], *list, *s;
	u32 h = 5381, i;
	int is = 0;
	HANDLE f;
	DWORD o;
	for (i = 0; i < n; i++)
		h = h * 33 ^ (unsigned char)src[i];
	wsprintfA(key, "%08x", h);
	if (!add) {
		if ((list = readAll("slow.txt", NULL)) == NULL)
			return 0;
		for (s = list; *s && !is; s++) {
			for (i = 0; i < 8 && s[i] == key[i]; i++)
				;
			is = i == 8;
		}
		drop(list);
		return is;
	}
	path(p, "slow.txt");
	f = CreateFileA(p, FILE_APPEND_DATA, FILE_SHARE_READ, NULL, OPEN_ALWAYS, 0, NULL);
	if (f != INVALID_HANDLE_VALUE) {
		lstrcatA(key, "\n");
		WriteFile(f, key, 9, &o, NULL);
		CloseHandle(f);
	}
	return 1;
}

static DWORD *compile(const char *src, u32 n, const char *entry, const char *profile, const char *name, ID3DBlob **code)
{
	static Compile f;
	ID3DBlob *err = NULL;
	HRESULT r;
	u32 i = 0;
	int loops = 0, late = 0;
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
	if (slowOne(src, n, 0)) {
		say("effect error in %s: it took too long to prepare the last time, so it is left out. Press Apply to game to try it again", name);
		return NULL;
	}
	/* loops stay loops (D3DXSHADER_PREFER_FLOW_CONTROL): unrolled they are too long for some cards */
	for (; i + 4 < n && !loops; i++)
		loops = src[i] == 'f' && src[i + 1] == 'o' && src[i + 2] == 'r' && (src[i + 3] == '(' || src[i + 3] == ' ');
	r = compileSoon(f, src, n, entry, profile, loops ? 1 << 10 : 0, code, &err, &late);
	if (late) {
		slowOne(src, n, 1);
		say("effect error in %s: after %u seconds the shader was still not ready, so the game goes on without it. Its author should make it shorter, or take the loops out", name, TOO_LONG / 1000);
		return NULL;
	}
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
	while (swarmN) {
		swarmN--;
		IDirect3DPixelShader9_Release(swarm[swarmN].paint);
		if (swarm[swarmN].wings)
			IDirect3DTexture9_Release(swarm[swarmN].wings);
		swarm[swarmN].wings = NULL;
	}
	if (printPaint)
		IDirect3DPixelShader9_Release(printPaint);
	printPaint = NULL;
	if (printSoles)
		IDirect3DTexture9_Release(printSoles);
	printSoles = NULL;
	solesN = 0;
	sceneN = lightN = shineN = windN = 0;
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

/* whole numbers with spaces between, each a thousand times what is meant */
static void thousandths(const char *s, float *to, u32 n)
{
	u32 i;
	for (i = 0; i < n; i++) {
		int v = 0, minus = 0;
		while (*s == ' ')
			s++;
		if (*s == '-')
			minus = 1, s++;
		while (*s >= '0' && *s <= '9')
			v = v * 10 + *s++ - '0';
		to[i] = (float)(minus ? -v : v) / 1000;
	}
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

/* corners go through as they are, for whatever covers all of the picture */
static int makeWhole(IDirect3DDevice9 *dev)
{
	static const char src[] = "void main(float4 p:POSITION,float2 t:TEXCOORD0,out float4 o:POSITION,out float2 u:TEXCOORD0){o=p;u=t;}";
	ID3DBlob *c;
	DWORD *code;
	if (!vs && (code = compile(src, sizeof src - 1, "main", "vs_3_0", "the vertex shader", &c)) != NULL) {
		if (FAILED(IDirect3DDevice9_CreateVertexShader(dev, code, &vs)))
			vs = NULL;
		c->lpVtbl->Release(c);
	}
	return vs != NULL;
}

static void loadEffects(IDirect3DDevice9 *dev)
{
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
	if (*list)
		makeWhole(dev);
	for (s = list; *s && fxN < MAXFX;) {
		char *line = s, *file, *title, *use, *src, *numbers, *pics, *kinds;
		Fx e;
		DWORD n;
		u32 k;
		while (*s && *s != '\n' && *s != '\r')
			s++;
		while (*s == '\n' || *s == '\r')
			*s++ = 0;
		file = column(&line);
		title = column(&line);
		use = column(&line);
		numbers = column(&line);
		if (!*file || !vs)
			continue;
		if (uses(use, 'v')) {
			thousandths(numbers, windAt, 6);
			windN = 1;
			for (n = 0, k = 0; k < skyN; k++)
				n += (sky[k].id & 0xff) == LEAF || (sky[k].id & 0xff) == LOW;
			say("effect ready: %s, %u leaves known, each in all of its sizes", title, n);
			continue;
		}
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
		if ((uses(use, 's') || uses(use, 'w')) && !flatten) {
			static const char distance[] = "sampler D:register(s1);float4 Cam:register(c2);float4 main(float2 uv:TEXCOORD0):COLOR{return Cam.y/min(tex2D(D,uv).r-Cam.x,-1e-7);}";
			flatten = pixelShader(dev, distance, sizeof distance - 1, "main", "the depth behind water");
		}
		if (uses(use, 's') || uses(use, 'g')) { /* one of a swarm, or prints on the ground */
			static const char pass[] = "void main(float4 p:POSITION,float4 a:TEXCOORD0,float4 b:TEXCOORD1,out float4 o:POSITION,out float4 c:TEXCOORD0,out float4 e:TEXCOORD1){o=p;c=a;e=b;}";
			if (!swarmVs && (code = compile(pass, sizeof pass - 1, "main", "vs_3_0", "the places of a swarm", &c)) != NULL) {
				if (FAILED(IDirect3DDevice9_CreateVertexShader(dev, code, &swarmVs)))
					swarmVs = NULL;
				c->lpVtbl->Release(c);
			}
			if (uses(use, 'g')) {
				if (!printPaint && swarmVs && (printPaint = pixelShader(dev, src, n, "main", title)) != NULL) {
					thousandths(numbers, printAt, G_NUMBERS);
					pics = column(&line);
					kinds = column(&line);
					solesN = *kinds >= '1' && *kinds <= '3' ? (u32)(*kinds - '0') : 0;
					printSoles = solesN && *pics ? loadDDS(dev, pics) : NULL;
					say("effect ready: %s", title);
				}
				drop(src);
				continue;
			}
			if (swarmN == SWARMS)
				say("effect error in %s: there are %u others that fly or walk around, more cannot be", title, swarmN);
			if (swarmN < SWARMS && swarmVs && (swarm[swarmN].paint = pixelShader(dev, src, n, "main", title)) != NULL) {
				if (lstrcmpA(swarm[swarmN].title, title)) { /* others than before */
					swarm[swarmN].shown = 0;
					swarm[swarmN].told = 0;
				}
				lstrcpynA(swarm[swarmN].title, title, sizeof swarm[0].title);
				thousandths(numbers, swarm[swarmN].n, S_NUMBERS);
				pics = column(&line);
				kinds = column(&line);
				lstrcpynA(swarm[swarmN].zones, column(&line), sizeof swarm[0].zones);
				k = *kinds >= '1' && *kinds <= '8' ? *kinds - '0' : 0;
				if (k != swarm[swarmN].kinds)
					swarm[swarmN].shown = 0; /* so that there are some of each */
				swarm[swarmN].kinds = k;
				swarm[swarmN].whole = swarm[swarmN].kinds && kinds[1] == 'w'; /* pictures with both wings and the body */
				swarm[swarmN].wings = swarm[swarmN].kinds && *pics ? loadDDS(dev, pics) : NULL;
				if (!swarm[swarmN].wings)
					swarm[swarmN].kinds = 0;
				say("effect ready: %s%s", title, !swarm[swarmN].kinds ? "" : swarm[swarmN].whole ? ", with whole insects" : ", with wings of the game");
				swarmN++;
			}
			drop(src);
			continue;
		}
		if (uses(use, 'w')) {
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

static IDirect3DTexture9 *trail; /* the scene of the picture before, with what is left of those before it */
static void noGround(void);
static void noGroundLook(void);
static void noTargets(void)
{
	u32 i;
	noGround();
	if (trail)
		IDirect3DTexture9_Release(trail);
	trail = NULL;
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

static IDirect3DPixelShader9 *panelPs;  /* for the letters of panel.h */
static void allGone(void)
{
	u32 i;
	if (panelPs)
		IDirect3DPixelShader9_Release(panelPs);
	panelPs = NULL;
	noTargets();
	noEffects();
	waterVsN = placedVsN = 0;
	if (shifted)
		IDirect3DVertexShader9_Release(shifted);
	shifted = NULL;
	while (windVsN) {
		windVsN--;
		if (windVs[windVsN].with)
			IDirect3DVertexShader9_Release(windVs[windVsN].with);
	}
	if (swarmVs)
		IDirect3DVertexShader9_Release(swarmVs);
	swarmVs = NULL;
	noGroundLook();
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
	if (trailMix)
		IDirect3DPixelShader9_Release(trailMix);
	trailMix = NULL;
	trailTried = trailCan = 0;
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
	float c[64];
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
	IDirect3DDevice9_GetPixelShaderConstantF(d, 0, was.c, 16);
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
	IDirect3DDevice9_SetPixelShaderConstantF(d, 0, was.c, 16);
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

/* While the view goes to the eyes of the hero or back, or behind the hero, what was seen before
   stays in the picture for a while. The game can do that by itself, but then it
   draws all of the picture somewhere else, where this layer does not see it:
   the display jumped to its own size, and the effects went off. So it is done
   here, as strong as there, with the scene only and before the display. */
static u32 walkAt, trailFrame, trailN;       /* the notes of runtime/walk */
static LONGLONG trailTime;
static void trailDraw(IDirect3DDevice9 *d)
{
	IDirect3DSurface9 *back = NULL, *to = NULL, *ds = NULL;
	D3DSURFACE_DESC b;
	LONGLONG t = ticks();
	float y = (float)((double)(t - trailTime) * pace.each * (20 * 0.693147 / 1000)), c[4] = { 0 };
	u32 i;
	int fresh = trail && trailFrame == frames - 1 && y > 0;
	y = y > 2 ? 2 : y;
	c[0] = 1 / (1 + y * (1 + y * (0.5f + y * (0.166667f + y * 0.0416667f)))); /* half is left after a 20th of a second */
	if (!trailMix || FAILED(IDirect3DDevice9_GetBackBuffer(d, 0, 0, D3DBACKBUFFER_TYPE_MONO, &back)))
		return;
	IDirect3DSurface9_GetDesc(back, &b);
	if (!targets(d, &b))
		goto end;
	if (!trail && FAILED(IDirect3DDevice9_CreateTexture(d, b.Width, b.Height, 1, D3DUSAGE_RENDERTARGET, b.Format, D3DPOOL_DEFAULT, &trail, NULL))) {
		trail = NULL;
		goto end;
	}
	if ((to = surfaceOf(trail)) == NULL)
		goto end;
	if (fresh && (now.inScene || SUCCEEDED(IDirect3DDevice9_BeginScene(d)))) {
		if (FAILED(IDirect3DDevice9_GetDepthStencilSurface(d, &ds)))
			ds = NULL;
		keep(d);
		IDirect3DDevice9_SetDepthStencilSurface(d, NULL);
		for (i = 0; i < PLAIN; i++)
			IDirect3DDevice9_SetRenderState(d, plain[i][0], plain[i][1]);
		IDirect3DDevice9_SetRenderState(d, D3DRS_ALPHABLENDENABLE, 1);
		for (i = 0; i < SAMPLER; i++)
			IDirect3DDevice9_SetSamplerState(d, 0, samplerStates[i], i < 2 ? D3DTADDRESS_CLAMP : i < 4 ? D3DTEXF_POINT : 0);
		IDirect3DDevice9_SetFVF(d, D3DFVF_XYZW | D3DFVF_TEX1);
		IDirect3DDevice9_SetVertexShader(d, vs);
		IDirect3DDevice9_SetPixelShaderConstantF(d, 0, c, 1);
		IDirect3DDevice9_SetTexture(d, 0, (IDirect3DBaseTexture9 *)trail);
		quad(d, back, b.Width, b.Height, trailMix);
		trailN++;
		IDirect3DDevice9_SetTexture(d, 0, NULL);
		IDirect3DDevice9_SetDepthStencilSurface(d, ds);
		putBack(d);
		if (ds)
			IDirect3DSurface9_Release(ds);
		if (!now.inScene)
			IDirect3DDevice9_EndScene(d);
	}
	if (SUCCEEDED(IDirect3DDevice9_StretchRect(d, back, NULL, to, NULL, D3DTEXF_NONE))) {
		trailFrame = frames;
		trailTime = t;
	}
end:
	if (to)
		IDirect3DSurface9_Release(to);
	IDirect3DSurface9_Release(back);
}

static int peek(const void *a, void *out, SIZE_T n);
static u32 section(u32 first, u32 second);
static int gameBlur, blurHook, wayCan;       /* what the game asked for; whether that is known; the first person of runtime/walk is there */
static int trailOn(void) /* is the view on its way? */
{
	int v = 0;
	return trailCan && (gameBlur || (wayCan && peek((void *)(walkAt + 376), &v, 4) && v == 2));
}

/* The game asks for the same blur when the camera goes back behind the hero,
   when it takes aim, and on other ways of the camera. All of them go through one function,
   which gets here first: the game is told that no blur is wanted, and the layer
   does it. The strength is always the same. */
typedef void(__attribute__((fastcall)) *Blur)(void *scene, void *none, float much);
static Blur blurBefore;
static void __attribute__((fastcall)) onBlur(void *scene, void *none, float much)
{
	gameBlur = trailCan && much > 0;
	blurBefore(scene, none, gameBlur ? 0 : much);
}
static void hookBlur(void)
{
	static const unsigned char begin[8] = { 0x51, 0xd9, 0xee, 0x53, 0xd8, 0x5c, 0x24, 0x0c }; /* push ecx, fldz, push ebx, fcomp [esp+12] */
	static int tried;
	unsigned char now_[8], *f, *back;
	DWORD was_, i;
	if (tried)
		return;
	tried = 1;
	f = inGame("?SetMotionBlur@CSceneManager@@QAEXM@Z");
	if (!f || !peek(f, now_, 8))
		return;
	for (i = 0; i < 8; i++)
		if (now_[i] != begin[i]) {
			say("the blur of the game is not as it is known, and left alone");
			return;
		}
	back = VirtualAlloc(NULL, 16, MEM_COMMIT | MEM_RESERVE, PAGE_EXECUTE_READWRITE);
	if (!back || !VirtualProtect(f, 8, PAGE_EXECUTE_READWRITE, &was_))
		return;
	memcpy(back, begin, 8); /* what the jump takes the place of, and on with the rest */
	back[8] = 0xe9;
	*(u32 *)(back + 9) = (u32)(UINT_PTR)(f + 8) - (u32)(UINT_PTR)(back + 13);
	blurBefore = (Blur)(UINT_PTR)back;
	f[0] = 0xe9;
	*(u32 *)(f + 1) = (u32)(UINT_PTR)onBlur - (u32)(UINT_PTR)(f + 5);
	VirtualProtect(f, 8, was_, &was_);
	FlushInstructionCache(GetCurrentProcess(), f, 8);
	blurHook = 1;
	say("the blur of the camera is drawn here, below the display");
}
/* after each picture */
static void trailLook(IDirect3DDevice9 *d)
{
	static const char src[] = "sampler s:register(s0);float4 K:register(c0);float4 main(float2 t:TEXCOORD0):COLOR{return float4(tex2D(s,t).rgb,K.x);}";
	static int looked, said;
	static u32 wayN;
	int there = 0;
	if (!looked) {
		looked = 1;
		walkAt = section(0x7865682e, 0x6d61); /* .hexam */
		if (walkAt && !peek((void *)walkAt, &walkAt, 4))
			walkAt = 0;
	}
	trailCan = wayCan = 0;
	if (!walkAt && !(sceneN || water || hudOn || windN || swarmN || printPaint))
		return;
	hookBlur();
	if (!trailMix && !trailTried) {
		trailTried = 1;
		if (makeWhole(d))
			trailMix = pixelShader(d, src, sizeof src - 1, "main", "the blur of the camera");
	}
	if (walkAt && peek((void *)(walkAt + 436), &there, 4)) {
		if (there != (trailMix != NULL))
			*(volatile int *)(walkAt + 436) = trailMix != NULL;
		wayCan = trailMix != NULL;
	}
	trailCan = trailMix && (wayCan || blurHook);
	if (!trailCan)
		gameBlur = 0;
	if (trailOn())
		wayN++;
	else if (wayN) {
		if (said++ < 40)
			say("a way of the camera: %u pictures, %u of them blurred", wayN, trailN);
		wayN = trailN = 0;
	}
}

/* ------------------------------------------------- wind in the leaves */
/* Leaves are known by their textures. While one is set, the vertex shader of
   the game is another one, in which the place of a corner is moved before it is
   used for anything. All that is moved works with places in the world, so that
   what lies side by side moves alike, however it is turned or stretched. Things
   are drawn once for each lamp, and all of it has to come out the same, so what
   is needed of the camera is taken once for a picture. */
#define LEAF_C 250                    /* the game uses the numbers below 96 */
static struct { u32 frame, seen; double t; LONGLONG at; float x, y, gust, force; } breeze;
static struct { u32 vb, what, whole; Drawn g; float m[16]; } leafWas[256]; /* leaves of this picture: they are drawn again for more light, without their texture */
static u32 leafWasN, leafWasFrame;
static int insideNow(void);

static float sine(float v)
{
	__asm__("fsin" : "+t"(v));
	return v;
}
static double part1(double v) { return v - (double)(int)v + (v < 0 ? 1 : 0); }

static IDirect3DVertexShader9 *withWind(IDirect3DDevice9 *d, IDirect3DVertexShader9 *v)
{
	IDirect3DVertexShader9 *n = NULL;
	UINT size = 0;
	DWORD *a, *b, a0;
	u32 i, k, o = 1, len, end, two, at = 0xffff, A, B, temps = 0, until = 0, skin = 0, put = 0, dst;
	for (i = 0; i < windVsN; i++)
		if (windVs[i].old == v)
			return windVs[i].with;
	if (windVsN == sizeof windVs / sizeof windVs[0] || FAILED(IDirect3DVertexShader9_GetFunction(v, NULL, &size)) || size < 8 || size > 65536 || size % 4)
		return NULL;
	a = get(size);
	b = get(size + 256);
	end = size / 4;
	if (!a || !b || FAILED(IDirect3DVertexShader9_GetFunction(v, a, &size)) || (a[0] >> 16) != 0xfffe || (a[0] >> 8 & 255) < 1 || (a[0] >> 8 & 255) > 2)
		goto done;
	two = (a[0] >> 8 & 255) == 2;
#define LENGTH(i) \
	if ((a[i] & 0xffff) == 0xfffe) \
		len = 1 + (a[i] >> 16 & 0x7fff); \
	else if (two) \
		len = 1 + (a[i] >> 24 & 15); \
	else if ((a[i] & 0xffff) == 0x51) \
		len = 6; \
	else \
		for (len = 1; i + len < end && a[i + len] >> 31; len++) \
			; \
	if (i + len > end) \
		goto done;
	/* which one is the place, and what is free */
	for (i = 1; i < end && a[i] != 0xffff; i += len) {
		u32 op = a[i] & 0xffff;
		LENGTH(i)
		if (op == 0xfffe || op == 0x51)
			continue;
		if (op == 0x1f) {
			if (len == 3 && (a[i + 1] & 0xf000f) == 0)
				at = a[i + 2] & 0x7ff;
			else if (len == 3 && (a[i + 1] & 15) == 1)
				skin = 1;
			continue;
		}
		for (k = 1; k < len; k++)
			if ((a[i + k] & 0x70001800) == 0x10000000 && (a[i + k] & 0x7ff) == at)
				until = i;
	}
	/* The new place needs a register that nothing else uses until it was read
	   for the last time. What it is worked out in can be any other, as all of
	   them are empty at the start. */
	for (k = 1; k <= until; k += len) {
		u32 j, op = a[k] & 0xffff;
		LENGTH(k)
		for (j = 1; j < len && op != 0xfffe && op != 0x51 && op != 0x1f; j++)
			if (!(a[k + j] & 0x70001800))
				temps |= 1u << (a[k + j] & 31);
	}
	for (B = 0; B < 12 && temps >> B & 1; B++)
		;
	A = B ? 0 : 1;
	if (i >= end || at == 0xffff || skin || B >= 12 || !until)
		goto done;
	b[0] = a[0];
	for (i = 1; a[i] != 0xffff; i += len) {
		u32 op = a[i] & 0xffff;
		LENGTH(i)
		if (!put && op != 0xfffe && op != 0x51 && op != 0x1f) {
#define T(r, mask) (0x80000000 | (mask) << 16 | (r))          /* written to */
#define S(kind, r, order) (0x80000000 | (u32)(kind) << 28 | (order) << 16 | (r)) /* read: 0 of its own, 1 of the corner, 2 a number */
#define DO(op, n) b[o++] = (op) | (two ? (n) << 24 : 0)
			put = 1;
			DO(9, 3); b[o++] = T(A, 1); b[o++] = S(1, at, 0xe4); b[o++] = S(2, LEAF_C, 0xe4);
			DO(9, 3); b[o++] = T(A, 2); b[o++] = S(1, at, 0xe4); b[o++] = S(2, LEAF_C + 1, 0xe4);
			DO(19, 2); b[o++] = T(A, 3); b[o++] = S(0, A, 0xe4);
			DO(4, 4); b[o++] = T(A, 3); b[o++] = S(0, A, 0xe4); b[o++] = S(2, LEAF_C + 4, 0); b[o++] = S(2, LEAF_C + 4, 0x55) | 1 << 24; /* from -1 to 1 */
			DO(11, 3); b[o++] = T(A, 12); b[o++] = S(0, A, 0x44); b[o++] = S(0, A, 0x44) | 1 << 24;
			DO(4, 4); b[o++] = T(A, 3); b[o++] = S(0, A, 0xe4); b[o++] = S(0, A, 0xee) | 1 << 24; b[o++] = S(0, A, 0xe4); /* nearly a sine, a quarter as high */
			DO(4, 4); b[o++] = T(B, 15); b[o++] = S(0, A, 0); b[o++] = S(2, LEAF_C + 2, 0xe4); b[o++] = S(1, at, 0xe4);
			DO(4, 4); b[o++] = T(B, 15); b[o++] = S(0, A, 0x55); b[o++] = S(2, LEAF_C + 3, 0xe4); b[o++] = S(0, B, 0xe4);
#undef T
#undef S
#undef DO
		}
		b[o] = a[i];
		for (k = 1; k < len; k++) {
			dst = a[i + k];
			if (op != 0xfffe && op != 0x51 && op != 0x1f && (dst & 0x70001800) == 0x10000000 && (dst & 0x7ff) == at)
				dst = (dst & ~0x700007ffu) | B;
			b[o + k] = dst;
		}
		o += len;
	}
	b[o] = 0xffff;
	if (!put || FAILED(IDirect3DDevice9_CreateVertexShader(d, b, &n)))
		n = NULL;
done:
	a0 = a ? a[0] : 0;
	drop(a);
	drop(b);
	windVs[windVsN].old = v;
	windVs[windVsN++].with = n;
	if (!n)
		say("wind: a vertex shader stays as it is, its leaves only sway: version %x, %u words, place %d, bones %u, last read at %u, registers %x, %s", a0 & 0xffff, size / 4, at == 0xffff ? -1 : (int)at, skin, until, temps, put ? "refused" : "not made");
	return n;
}

/* Before the game draws something it puts down where that is in the world, and
   beside it the matrix from the world to the picture. With that it does not
   matter which picture it is: the one on the screen, or the one that a lamp
   sees, of which the shadows are made. Found by the function that does it. */
static const float *placeOf, *sightOf;
static void findPlace(void)
{
	const unsigned char *b = (const unsigned char *)exe, *h = b + *(const u32 *)(b + 0x3c), *p, *q;
	u32 all = *(const u32 *)(h + 0x50), i, n = *(const u32 *)(h + 0x1c), from = *(const u32 *)(h + 0x2c);
	if (from > all || n > all - from || n < 64)
		return;
	for (p = b + from, i = 0; i < n - 48; i++, p++) {
		/* push esi, call, add esp 4, push the matrix, push esi, lea eax [esp+18], push eax, call it */
		if (p[0] != 0x56 || p[1] != 0xe8 || p[6] != 0x83 || p[7] != 0xc4 || p[8] != 4 || p[9] != 0x68 || p[14] != 0x56 || p[15] != 0x8d || p[16] != 0x44 || p[17] != 0x24 || p[18] != 0x18 || p[19] != 0x50 || p[20] != 0xff || p[21] != 0x15)
			continue;
		q = p + 6 + *(const int *)(p + 2);
		if (q < b + from || q > b + from + n - 48)
			continue;
		if (q[36] != 0xbf || q[41] != 0xf3 || q[42] != 0xa5) /* mov edi, the place; rep movs */
			continue;
		if (*(const u32 *)(p + 10) - (u32)(UINT_PTR)b >= all - 64 || *(const u32 *)(q + 37) - (u32)(UINT_PTR)b >= all - 64)
			continue;
		sightOf = (const float *)(UINT_PTR)*(const u32 *)(p + 10);
		placeOf = (const float *)(UINT_PTR)*(const u32 *)(q + 37);
		return;
	}
	say("wind: where things are is not known in this version of the game, so shadows of leaves stay still");
}

/* is that of the thing the game is about to draw? */
static int placeKnown(void)
{
	static int looked;
	u32 r, c, k;
	if (!looked) {
		looked = 1;
		findPlace();
	}
	if (!placeOf)
		return 0;
	for (c = 0; c < 4; c++)
		if (placeOf[4 * c + 3] != (c == 3 ? 1.0f : 0.0f))
			return 0;
	for (r = 0; r < 4; r++)
		for (c = 0; c < 4; c++) {
			float is = 0, much = 1e-6f, v;
			for (k = 0; k < 4; k++) {
				v = placeOf[4 * c + k] * sightOf[4 * k + r];
				is += v;
				much += v < 0 ? -v : v;
			}
			v = is - now.m[4 * r + c];
			if (!((v < 0 ? -v : v) <= much * 1e-4f))
				return 0;
		}
	return 1;
}

/* a direction of the world as the thing that is drawn sees it, times the square of its size */
static void inThing(const float *w, float *out)
{
	const float *m = now.m;
	float r = along(w, eye.r) * breeze.x, u = along(w, eye.u) * breeze.y, f = along(w, eye.f);
	u32 i;
	for (i = 0; i < 3; i++)
		out[i] = r * m[i] + u * m[4 + i] + f * m[12 + i];
}

/* For shaders that cannot be changed: all that is drawn at once sways as one, by
   the matrix from it to the picture. */
static void swayAll(IDirect3DDevice9 *d, const float *way, float much, const float *at, int placed)
{
	float m[16], by[3], p;
	u32 k;
	memcpy(m, now.m, sizeof m);
	p = (float)part1(breeze.t * 0.31 - (at[0] * way[0] + at[2] * way[1]) * 0.15);
	p = much * sine(p * 6.2831853f);
	by[0] = way[0] * p; by[1] = -0.12f * p; by[2] = way[1] * p;
	if (placed)
		for (k = 0; k < 4; k++)
			m[4 * k + 3] += by[0] * sightOf[k] + by[1] * sightOf[4 + k] + by[2] * sightOf[8 + k];
	else {
		p = along(by, eye.f);
		m[3] += along(by, eye.r) / breeze.x;
		m[7] += along(by, eye.u) / breeze.y;
		m[11] += now.a * p;
		m[15] += p;
	}
	for (k = 0; k < 16; k++)
		if (!(m[k] > -1e9f && m[k] < 1e9f))
			return;
	IDirect3DDevice9_SetVertexShaderConstantF(d, 3, m, 4);
}

/* The picture that a lamp sees is coarse: one of 1024 points for all that the
   sun shines on in view. Leaves that move less than one of these points seem to
   stand still in their shadow, though they move on the screen. This is how large
   such a point is in the world, a few steps in front of the camera, or 0. */
static float lampPoint(const float *way)
{
	float p[4], c[4], s, x, y, much = 0;
	u32 i, k;
	if (!lampW || !lampH || !eye.ok || eye.frame + 1 < frames)
		return 0;
	for (k = 0; k < 3; k++)
		p[k] = eye.at[k] + 6 * eye.f[k];
	p[3] = 1;
	for (k = 0; k < 4; k++)
		for (c[k] = 0, i = 0; i < 4; i++)
			c[k] += p[i] * sightOf[4 * i + k];
	if (!(c[3] > 1e-4f) || !(c[0] * c[0] < 9 * c[3] * c[3]) || !(c[1] * c[1] < 9 * c[3] * c[3]))
		return 0;
	for (i = 0; i < 2; i++) { /* along the wind, and across */
		float e = i ? -way[1] : way[0], f = i ? way[0] : way[1];
		s = e * sightOf[3] + f * sightOf[11];
		x = (e * sightOf[0] + f * sightOf[8] - c[0] / c[3] * s) / c[3] * 0.5f * (float)lampW;
		y = (e * sightOf[1] + f * sightOf[9] - c[1] / c[3] * s) / c[3] * 0.5f * (float)lampH;
		much += 0.5f * root(x * x + y * y);
	}
	return much > 0.5f && much < 1e5f ? 1 / much : 0;
}

/* Not all that has a shadow of leaves is known by the picture it is drawn with.
   For shadows the game uses other materials, and some things are there for the
   shadow alone. What the game draws from is the same for both, so leaves that
   were on the screen are known again by that. */
static struct { u32 index, a, n, what, when; int b; } leafShape[2048];
static u32 leafIndex;                 /* where the corners are listed */
static void shapeSeen(const Drawn *g, u32 what)
{
	u32 i, k, old = 0, age = 0, h = (leafIndex * 31 + g->a * 17 + g->n) * 2654435761u >> 21;
	if (!g->indexed || !leafIndex)
		return;
	for (i = 0; i < 8; i++) {
		k = (h + i) & 2047;
		if (leafShape[k].index == leafIndex && leafShape[k].a == g->a && leafShape[k].n == g->n && leafShape[k].b == g->b)
			break;
		if (!leafShape[k].index || frames - leafShape[k].when >= age) {
			age = leafShape[k].index ? frames - leafShape[k].when : 0xffffffff;
			old = k;
		}
	}
	if (i == 8) {
		k = old;
		leafShape[k].index = leafIndex; leafShape[k].a = g->a; leafShape[k].n = g->n; leafShape[k].b = g->b;
	}
	leafShape[k].what = what;
	leafShape[k].when = frames;
}
static u32 shapeOf(const Drawn *g)
{
	u32 i, k, h = (leafIndex * 31 + g->a * 17 + g->n) * 2654435761u >> 21;
	if (!g->indexed || !leafIndex)
		return 0;
	for (i = 0; i < 8; i++) {
		k = (h + i) & 2047;
		if (leafShape[k].index == leafIndex && leafShape[k].a == g->a && leafShape[k].n == g->n && leafShape[k].b == g->b)
			return frames - leafShape[k].when < 36000 ? leafShape[k].what : 0;
	}
	return 0;
}

/* the name of a picture of the game, from a list that the editor makes */
static void nameOf(void *t, char *to, int most)
{
	static char *list;
	static int looked;
	char key[40], *p, *q;
	Slot *s;
	int i;
	lstrcpynA(to, "?", most);
	if (!looked) {
		looked = 1;
		list = readAll("pictures.txt", NULL);
	}
	EnterCriticalSection(&cs);
	s = slotOf(t, 0);
	wsprintfA(key, "%08x %08x %08x ", s ? s->key[0] : 0, s ? s->key[1] : 0, s ? s->key[2] : 0);
	LeaveCriticalSection(&cs);
	lstrcpynA(to, key, most);
	for (p = list; p && *p; p = *q ? q + 1 : q) {
		for (q = p; *q && *q != '\n'; q++)
			;
		for (i = 0; i < 27 && p[i] == key[i]; i++)
			;
		if (i < 27)
			continue;
		for (p += 27, i = 0; p + i < q && p[i] != '\r' && i < most - 1; i++)
			to[i] = p[i];
		to[i] = 0;
		return;
	}
}

/* What has holes and a shadow, but is not known as leaves, or was not on the
   screen yet. If it is part of the place, and was never seen for some seconds
   while its shadow was, it is there to be a shadow of leaves. */
#define ALONE 0x100
#define STILL 0x7f /* it lies on the ground, see liesFlat */
static u32 mateOf(IDirect3DDevice9 *d, const Drawn *g, u32 leaf)
{
	DWORD test = 0;
	char name[64];
	u32 i, k, what;
	int fixed = 1;
	if (!leafUnder || (!leaf && (FAILED(IDirect3DDevice9_GetRenderState(d, D3DRS_ALPHATESTENABLE, &test)) || !test)))
		return leaf;
	for (what = leaf, i = 0; !what && i < leafMateN; i++)
		if (leafMate[i].t == leafUnder)
			what = leafMate[i].what;
	if (!what && (what = shapeOf(g)) != 0) {
		static int told;
		if (what == STILL)
			return 0;
		if (!told) {
			told = 1;
			say("wind: some leaves are drawn with another picture for their shadow");
		}
	}
	if (!placeKnown()) {
		static int told;
		if (!told) {
			told = 1;
			say("wind: the place of something with a shadow is not known");
		}
		return what;
	}
	for (i = 0; i < 16; i++)
		fixed &= placeOf[i] == (i % 5 ? 0.0f : 1.0f);
	if (!fixed)
		return what;
	for (i = 0; i < holeN && hole[i].t != leafUnder; i++)
		;
	if (i == holeN) {
		for (k = 0; k < holeN && hole[k].t; k++)
			;
		if (k == sizeof hole / sizeof hole[0])
			return what;
		i = k;
		if (k == holeN)
			holeN++;
		hole[i].t = leafUnder;
		hole[i].n = hole[i].shown = hole[i].told = 0;
		hole[i].last = frames;
	}
	if (hole[i].last != frames) {
		hole[i].last = frames;
		hole[i].n++;
	}
	if (hole[i].told < 1 && hole[i].n > 60) {
		static u32 lines;
		hole[i].told = 1;
		if (lines++ < 60) {
			nameOf(leafUnder, name, sizeof name);
			say("wind: shadow of %s: %s", name, leaf ? "leaves" : what ? "leaves, by their shape" : "not known as leaves");
		}
	}
	if (hole[i].shown || hole[i].n < 300 || !withWind(d, setVs))
		return what;
	if (hole[i].told < 2) {
		hole[i].told = 2;
		nameOf(leafUnder, name, sizeof name);
		say("wind: %s was never on the screen, only its shadow, so it moves as leaves do", name);
	}
	return (what ? what : LEAF) | ALONE;
}

static u32 dice = 2463534242u;
static float chance(void) /* from 0 to 1 */
{
	dice ^= dice << 13; dice ^= dice >> 17; dice ^= dice << 5;
	return (float)(dice >> 8) / 16777216.0f;
}
#include "perch.h"
#include "solid.h"

/* Sets the other shader when leaves are to be drawn, or other numbers for that
   of the game. The caller puts back what the game had, see leafBack. */
static int leafDrawn(IDirect3DDevice9 *d, const Drawn *g)
{
	static int told, wholeWind;
	int again = 0, placed, alone = 0, other = !now.onBack; /* another picture: what a lamp sees, or a mirror */
	IDirect3DVertexShader9 *v;
	const float *m = now.m, *n = windAt; /* strength, speed, flutter, gusts, direction */
	float c[20], w[3], way[2], at[3], large[3], size, x, y, less, sway, flutter;
	u32 i, k, leaf = leafAt[0] ? leafAt[0] : leafAt[1] ? leafAt[1] : leafAt[2] ? leafAt[2] : leafAt[3];
	if (perchFrame == frames && leaf && !other && !now.rhw && !now.flat && !now.done && chance() < 0.5f)
		perchDraw(d, g, leaf);
	if (!windN || off || now.rhw || !setVs)
		return 0;
	if (other) {
		static int toldN;
		leaf = mateOf(d, g, leaf);
		alone = (leaf & ALONE) != 0;
		leaf &= 0xff;
		if (!leaf || shapeOf(g) == STILL || !(placed = placeKnown()))
			return 0;
		if (!toldN) {
			toldN = 1;
			say("wind: the shadows of the leaves move with them");
		}
		v = withWind(d, setVs);
		goto moved;
	}
	if (now.flat || now.done)
		return 0;
	if (holeN && leafUnder)
		for (i = 0; i < holeN; i++)
			if (hole[i].t == leafUnder) {
				hole[i].shown = 1;
				break;
			}
	if (leafWasFrame != frames) {
		leafWasFrame = frames;
		leafWasN = 0;
	}
	if (!leaf && !leafWasN)
		return 0;
	if (leaf) {
		int still = liesFlat(d, g);
		shapeSeen(g, still ? STILL : leaf);
		if (still)
			return 0;
	}
	if (leaf && !leafAt[0] && leafUnder && leafMateN < sizeof leafMate / sizeof leafMate[0]) {
		for (i = 0; i < leafMateN && leafMate[i].t != leafUnder; i++)
			;
		if (i == leafMateN) {
			leafMate[leafMateN].t = leafUnder;
			leafMate[leafMateN++].what = leaf;
		}
	}
	for (i = 0; i < leafWasN; i++)
		if (leafWas[i].vb == leafStream && leafWas[i].g.v == g->v && leafWas[i].g.a == g->a && leafWas[i].g.n == g->n && leafWas[i].g.b == g->b && leafWas[i].g.t == g->t) {
			for (k = 0; k < 16 && leafWas[i].m[k] == m[k]; k++)
				;
			if (k == 16) {
				leaf = leafWas[i].what;
				again = 1;
				break;
			}
		}
	if (i == leafWasN) {
		if (!leaf)
			return 0;
		if (leafWasN < sizeof leafWas / sizeof leafWas[0]) {
			leafWas[leafWasN].vb = leafStream;
			leafWas[leafWasN].what = leaf;
			leafWas[leafWasN].g = *g;
			memcpy(leafWas[leafWasN++].m, m, sizeof leafWas[0].m);
		}
	}
	placed = placeKnown();
	if (!placed)
		lookEye();
	if (!placed && (!eye.ok || !(now.x > 0))) {
		static int blind;
		if (!blind) {
			blind = 1;
			say("wind: leaves in view, but the camera is not known");
		}
		return 0;
	}
	/* each time it is drawn it has to be moved in the same way */
	v = wholeWind || (i < leafWasN && again && leafWas[i].whole) ? NULL : withWind(d, setVs);
	if (!v && !wholeWind && i < leafWasN && again && !leafWas[i].whole) {
		wholeWind = 1;
		say("wind: some of the lamps have a shader that cannot be changed, so all leaves move as a whole");
	}
	if (i < sizeof leafWas / sizeof leafWas[0] && !again)
		leafWas[i].whole = !v;
moved:
	if (breeze.frame != frames + 1) {
		LONGLONG t = ticks();
		double dt = breeze.at ? (double)(t - breeze.at) * pace.each / 1000 : 0;
		breeze.at = t;
		breeze.frame = frames + 1;
		breeze.t += (dt > 0.1 ? 0.1 : dt) * n[1];
		if (breeze.t > 10000)
			breeze.t -= 10000;
		x = (float)breeze.t;
		breeze.gust = 0.5f + 0.25f * sine(x * 0.61f) + 0.17f * sine(x * 1.37f + 1) + 0.08f * sine(x * 2.9f + 2);
		breeze.gust = 1 + n[3] * (breeze.gust * 1.5f - 1);
		breeze.force = n[0] * (insideNow() ? n[5] : 1); /* there is hardly any wind in a house */
	}
	if (!placed && breeze.seen != frames + 1) {
		breeze.seen = frames + 1;
		breeze.x = now.x; breeze.y = now.y;
	}
	size = placed ? 1 : along(m + 12, m + 12); /* how much larger it is than it was made, squared */
	if (!(size > 1e-8f))
		return 0;
	for (k = 0; k < 3 && placed; k++)
		if (!((large[k] = along(placeOf + 4 * k, placeOf + 4 * k)) > 1e-8f))
			return 0;
	way[0] = sine(n[4] * 0.0174533f); way[1] = sine(n[4] * 0.0174533f + 1.5707963f);
	for (i = 0; i < 2; i++) { /* the wave that goes over all, and the leaves by themselves */
		static const float quick[] = { 0.31f, 1.23f };
		double p = breeze.t * quick[i];
		w[0] = i ? 1.31f : way[0] * 0.15f; w[1] = i ? 0.77f : 0.03f; w[2] = i ? -1.07f : way[1] * 0.15f;
		for (k = 0; k < 3; k++) {
			at[k] = placed ? placeOf[12 + k] : eye.at[k] + eye.r[k] * m[3] * breeze.x + eye.u[k] * m[7] * breeze.y + eye.f[k] * m[15];
			p -= (double)at[k] * w[k];
		}
		if (placed)
			for (k = 0; k < 3; k++)
				c[4 * i + k] = along(placeOf + 4 * k, w);
		else
			inThing(w, c + 4 * i);
		for (k = 0; k < 3; k++)
			c[4 * i + k] = -c[4 * i + k];
		c[4 * i + 3] = (float)part1(p);
	}
	less = leaf == LOW ? 0.3f : 1;
	sway = 0.07f * less * breeze.force * breeze.gust;
	flutter = 0.024f * (less < 1 ? 0.5f : 1) * breeze.force * n[2] * (0.4f + 0.6f * breeze.gust);
	if (other && breeze.force > 0) {
		static u32 toldW[4], toldN;
		float point = lampPoint(way), calm = (breeze.force < 0.5f ? 2 * breeze.force : 1) * (less < 1 ? 0.5f : 1) * (0.4f + 0.6f * breeze.gust);
		for (i = 0; i < toldN && toldW[i] != lampW; i++)
			;
		if (i == toldN && toldN < 4 && point > 0) {
			toldW[toldN++] = lampW;
			say("wind: a point of a shadow is %d mm, in a picture of %u by %u", (int)(point * 1000), lampW, lampH);
		}
		if (!(point > 0))
			point = lampW > 1 ? 0.04f : 0;
		x = 2.5f * point; y = 1.4f * point;
		x = (x < 0.22f ? x : 0.22f) * calm; y = (y < 0.08f ? y : 0.08f) * calm * (n[2] < 1 ? n[2] : 1);
		if (alone) { /* nothing on the screen has to go with it, and it is far up */
			x = 0.16f * calm;
			y = 0.06f * calm;
		}
		sway = sway > x ? sway : x;
		flutter = flutter > y ? flutter : y;
	}
	if (!told) {
		told = 1;
		say("wind: leaves move%s", v ? "" : ", as a whole");
	}
	if (!v) {
		swayAll(d, way, sway, at, placed);
		return 2;
	}
	x = 4 * sway / size; y = 4 * flutter / size;
	w[0] = way[0]; w[1] = -0.12f; w[2] = way[1];
	for (k = 0; k < 3 && placed; k++)
		c[8 + k] = along(placeOf + 4 * k, w) / large[k];
	if (!placed)
		inThing(w, c + 8);
	w[0] = way[1] * 0.6f; w[1] = 1; w[2] = -way[0] * 0.6f;
	for (k = 0; k < 3 && placed; k++)
		c[12 + k] = along(placeOf + 4 * k, w) / large[k];
	if (!placed)
		inThing(w, c + 12);
	for (k = 0; k < 3; k++) {
		c[8 + k] *= x; c[12 + k] *= y;
	}
	c[11] = c[15] = 0;
	c[16] = 2; c[17] = 1; c[18] = c[19] = 0;
	IDirect3DDevice9_SetVertexShaderConstantF(d, LEAF_C, c, 5);
	IDirect3DDevice9_SetVertexShader(d, v);
	return 1;
}
static void leafBack(IDirect3DDevice9 *d, int how)
{
	if (how == 1)
		IDirect3DDevice9_SetVertexShader(d, setVs);
	else if (how)
		IDirect3DDevice9_SetVertexShaderConstantF(d, 3, now.m, 4);
}

/* -------------------------------------------------- swarms of the mods */
/* Butterflies and the like, around the heroes. A shader of a mod paints one
   wing; where they fly and how the wings beat is worked out here. They are drawn
   once the scene is complete and before the effects, with the depth of the
   scene, so that they go behind things. */
static int menuOpen(int pass);
static const char *zoneAt(u32 off, char *b);
static int insideNow(void);

/* where the heroes are; the function that once printed the place of the player knows their list */
static u32 heroes(float (*to)[3])
{
	const unsigned char *f = inGame("?PrintPlayerPosition@@YAXXZ");
	char *a, *h;
	u32 i, k, n = 0;
	if (!f || f[6] != 0x8b || f[7] != 0x0d || !peek(f + 8, &a, 4) || !peek(a, &a, 4) || !a)
		return 0;
	for (i = 0; i < 4; i++) {
		float p[3], away = 0;
		if (!peek(a + 0x90 + 12 * i, &h, 4) || !h || !peek(h + 0x44, &h, 4) || !h || !peek(h + 0x18, p, 12))
			continue;
		for (k = 0; k < 3; k++)
			away += (p[k] - eye.at[k]) * (p[k] - eye.at[k]);
		if (away < 1600) /* else they are somewhere else, or it is no place */
			memcpy(to[n++], p, 12);
	}
	return n;
}

static void newAim(Fly *f, const float *n) /* seen from the hero, so that it goes along */
{
	float a = chance() * 6.2831853f, r = n[S_RADIUS] * (0.25f + 0.75f * root(chance()));
	f->to[0] = sine(a) * r;
	f->to[1] = n[S_LOW] + (n[S_HIGH] - n[S_LOW]) * chance();
	f->to[2] = sine(a + 1.5707963f) * r;
	f->next = 0.7f + 2.2f * chance();
}

static int hitsAt(float x, float y, float z, float x2, float y2, float z2);
static int groundAt(float x, float z, float y, float up, float down, float *is);
static int waterAt(float x, float z, float *y);
static void findWay(void);
static const void *clearWay;
enum { FLIES, LANDS, SITS };
#define SITTING 9.0f                  /* seconds, about */
static float sitWish(const float *n)
{
	float l = n[S_LAND] > 0.95f ? 0.95f : n[S_LAND];
	return SITTING * (1 - l) / l * (0.4f + 1.2f * chance());
}
static u32 satN[2];                   /* how many have sat down: on the ground, on a plant */

/* looks for a place to sit, now and then; most tries find none */
static int findSeat(Fly *f, const float *n, const float *home, int ground)
{
	float e[3], a, r, y[3], l;
	u32 i, k;
	if (perchN && (!ground || chance() < 0.65f))
		for (i = 0; i < 10; i++) {
			Perch *p = &perch[(u32)(chance() * (float)perchN) % perchN];
			for (k = 0; k < 3; k++)
				e[k] = p->at[k] - home[k];
			l = root(e[0] * e[0] + e[2] * e[2]);
			if (p->taken || l > n[S_RADIUS] * 1.4f + 1 || l < 0.9f || e[1] < -0.7f || e[1] > (n[S_HIGH] > 1.5f ? n[S_HIGH] : 1.5f) + 0.5f)
				continue;
			for (k = 0; k < 3; k++) /* up to a little before it */
				e[k] = p->at[k] + p->n[k] * 0.1f + (f->at[k] - p->at[k]) * 0.12f;
			if (freeWay(f->at, e, home[1] + 1.3f) < 1)
				continue;
			p->taken = 1; /* one is enough there, until it is found anew */
			memcpy(f->spot, p->at, 12);
			memcpy(f->up, p->n, 12);
			f->plant = 1;
			f->low = p->low;
			return 1;
		}
	if (!ground)
		return 0;
	a = chance() * 6.2831853f;
	r = 1 + (n[S_RADIUS] * 1.1f - 0.6f) * root(chance());
	e[0] = home[0] + sine(a) * r; e[2] = home[2] + sine(a + 1.5707963f) * r;
	if (!clearWay)
		findWay();
	if (!groundAt(e[0], e[2], home[1], 0.8f, 1.6f, &y[0]) || (waterAt(e[0], e[2], &l) && l > y[0] - 0.02f && l < y[0] + 20) ||
	    !groundAt(e[0] + 0.12f, e[2], y[0], 0.15f, 0.15f, &y[1]) || !groundAt(e[0], e[2] + 0.12f, y[0], 0.15f, 0.15f, &y[2]) ||
	    hitsAt(home[0], home[1] + 0.7f, home[2], e[0], y[0] + 0.15f, e[2]))
		return 0;
	e[1] = y[0] + 0.3f;
	if (hitsAt(f->at[0], f->at[1], f->at[2], e[0], y[0] + 0.15f, e[2]) || solidWay(f->at, e, home[1] + 1.3f) < 1)
		return 0;
	f->spot[0] = e[0]; f->spot[1] = y[0]; f->spot[2] = e[2];
	f->up[0] = (y[0] - y[1]) / 0.12f; f->up[1] = 1; f->up[2] = (y[0] - y[2]) / 0.12f;
	l = root(along(f->up, f->up));
	for (k = 0; k < 3; k++)
		f->up[k] /= l;
	f->plant = 0;
	return 1;
}

/* where it sits now, with its feet and the wind */
static void seatAt(const Fly *f, const float *n, float *to)
{
	float by[3] = { 0 };
	u32 k;
	if (f->plant)
		perchWind(f->spot, f->low, by);
	for (k = 0; k < 3; k++)
		to[k] = f->spot[k] + by[k] + f->up[k] * (0.008f + 0.0006f * n[S_SIZE]);
}

/* whether the flight goes on as always, or this has moved it */
static int seatOn(Fly *f, const float *n, const float *home, float dt, int ground)
{
	float to[3], d[3], l, k, away = root((f->at[0] - home[0]) * (f->at[0] - home[0]) + (f->at[2] - home[2]) * (f->at[2] - home[2]));
	u32 i;
	if (f->mode == SITS)
		f->sat = f->sat + dt * 4 > 1 ? 1 : f->sat + dt * 4;
	else
		f->sat = f->sat - dt * 6 < 0 ? 0 : f->sat - dt * 6;
	if (f->mode == FLIES) {
		f->lay = f->lay - dt * 3 < 0 ? 0 : f->lay - dt * 3;
		if (f->in < 1 || (f->wish -= dt) > 0)
			return 0;
		if (!findSeat(f, n, home, ground)) {
			f->wish = 0.4f + 0.8f * chance();
			return 0;
		}
		f->mode = LANDS;
		f->t = 9;
	}
	f->t -= dt;
	seatAt(f, n, to);
	for (l = 0, i = 0; i < 3; i++) {
		d[i] = to[i] - f->at[i];
		l += d[i] * d[i];
	}
	l = root(l);
	k = f->plant ? 0.45f : 0.75f; /* so close may a hero come */
	if (f->t < 0 || (away < k && home[1] > f->at[1] - 2.2f) || away > n[S_RADIUS] * 1.6f + 3) {
		f->wish = f->mode == SITS ? sitWish(n) : 1 + chance();
		if (f->mode == SITS) /* up and away */
			for (i = 0; i < 3; i++)
				f->way[i] = f->up[i] * 0.5f + (i == 1 ? 0.7f : (f->at[i] - home[i]) / (away + 0.1f) * 0.5f + (chance() - 0.5f) * 0.6f);
		f->mode = FLIES;
		newAim(f, n);
		return 0;
	}
	if (f->mode == SITS) {
		k = 14 * dt > 1 ? 1 : 14 * dt;
		for (i = 0; i < 3; i++) { /* the last bit of the way, and then it goes along with the leaf */
			f->off[i] -= f->off[i] * k;
			f->at[i] = to[i] + f->off[i];
			f->way[i] = 0;
		}
		f->lay = f->plant ? 0 : f->lay + dt * 5 > 1 ? 1 : f->lay + dt * 5;
		f->beat += dt * (0.7f + 0.9f * part1(f->seed * 5.3f)); /* the wings open and close slowly */
		return 1;
	}
	/* it comes from above, slower and slower */
	if (l > 0.2f)
		d[1] += l * 0.35f;
	for (k = 0, i = 0; i < 3; i++)
		k += d[i] * d[i];
	k = root(k) + 1e-4f;
	for (i = 0; i < 3; i++) {
		float want = d[i] / k * (0.22f + (l < 2 ? 0.75f * l : 1.5f)) * (n[S_SPEED] > 0.4f ? n[S_SPEED] : 0.4f), much = l < 1 ? l : 1;
		f->way[i] += (want - f->way[i]) * (6 * dt > 1 ? 1 : 6 * dt) + (chance() - 0.5f) * 5 * n[S_FLUTTER] * much * (3 * dt > 1 ? 1 : 3 * dt);
		f->at[i] += f->way[i] * dt;
	}
	f->beat += dt * n[S_FLAP] * 6.2831853f * (0.85f + 0.3f * f->seed);
	if (l < 0.045f) {
		f->mode = SITS;
		for (i = 0; i < 3; i++)
			f->off[i] = f->at[i] - to[i];
		f->t = SITTING * (0.4f + 1.2f * chance());
		/* on a leaf that stands the head is up, else it looks where it came from */
		for (i = 0; i < 3; i++)
			d[i] = f->up[1] < 0.6f ? (i == 1) + 0.3f * f->way[i] : f->way[i];
		l = along(d, f->up);
		for (i = 0; i < 3; i++)
			d[i] -= f->up[i] * l;
		if (!(root(along(d, d)) > 1e-3f)) {
			d[0] = f->up[1]; d[1] = -f->up[0]; d[2] = 0;
		}
		l = root(along(d, d)) + 1e-9f;
		for (i = 0; i < 3; i++)
			f->head[i] = d[i] / l;
		if (satN[f->plant]++ < 3)
			say("swarm: one sits on %s, %d cm from the hero and %d cm higher", f->plant ? "a plant" : "the ground", (int)(away * 100), (int)((f->at[1] - home[1]) * 100));
	}
	return 1;
}

#define ROOF 1.3f                     /* so high above the feet of a hero, what lies flat is no floor any more */
/* an aim that can be reached; the nearest free part of the way will do */
static int freeAim(Fly *f, const float *n, const float *home, u32 tries)
{
	float to[3], t, l, best = 0, is[3] = { f->to[0], f->to[1], f->to[2] };
	u32 i;
	while (tries--) {
		newAim(f, n);
		for (l = 0, i = 0; i < 3; i++) {
			to[i] = home[i] + f->to[i];
			l += (to[i] - f->at[i]) * (to[i] - f->at[i]);
		}
		l = root(l);
		t = freeWay(f->at, to, home[1] + ROOF);
		if (t < 1)
			t = l > 0.3f ? t - 0.3f / l : 0;
		if (t * l > best) {
			best = t * l;
			for (i = 0; i < 3; i++)
				is[i] = f->at[i] + (to[i] - f->at[i]) * t - home[i];
		}
		if (best > 0.8f)
			break;
	}
	memcpy(f->to, is, 12);
	return best > 0.25f;
}
/* Keeps it out of what is solid, after it has moved. */
static void flyGuard(Fly *f, const float *n, const float *home, float dt, const float *before)
{
	float roof = home[1] + ROOF, e[3], v[3], l, k, part, chest[3] = { home[0], home[1] + 1, home[2] };
	u32 i;
	int stop = solidAt(f->at, roof) && !solidAt(before, roof);
	for (l = 0, i = 0; i < 3; i++) {
		v[i] = f->mode == LANDS ? f->spot[i] - f->at[i] : 0;
		l += v[i] * v[i];
	}
	if (f->mode == LANDS && l < 0.5f * 0.5f) { /* what it lands on is solid */
		memcpy(f->safe, f->at, 12);
		return;
	}
	for (k = 0, i = 0; i < 3; i++)
		k += (f->at[i] - f->safe[i]) * (f->at[i] - f->safe[i]);
	if (!stop && ((f->look -= dt) < 0 || k > 0.2f * 0.2f)) {
		f->look = 0.1f + 0.05f * chance();
		k = root(k);
		l = root(along(f->way, f->way)) + 1e-4f;
		part = 0.2f + 0.12f * l; /* so far ahead */
		for (i = 0; i < 3; i++)
			e[i] = f->at[i] + f->way[i] / l * part;
		if (hits(f->safe, f->at, &l)) { /* it is behind a wall already */
			memcpy(f->at, f->safe, 12);
			stop = 1;
		} else if (hits(f->at, e, &l) || solidWay(f->at, e, roof) < 1) {
			memcpy(f->safe, f->at, 12);
			stop = 2;
		} else
			memcpy(f->safe, f->at, 12);
	} else if (stop) {
		memcpy(f->at, before, 12);
		memcpy(f->safe, before, 12);
	}
	if (stop) {
		if (f->mode == LANDS) {
			f->mode = FLIES;
			f->wish = 0.6f + chance();
		}
		k = root(along(f->way, f->way));
		if (freeAim(f, n, home, 4)) {
			for (l = 0, i = 0; i < 3; i++) {
				v[i] = home[i] + f->to[i] - f->at[i];
				l += v[i] * v[i];
			}
			l = root(l) + 1e-4f;
			k = k > n[S_SPEED] ? n[S_SPEED] : k;
			for (i = 0; i < 3; i++) /* it turns, and soon has its speed again */
				f->way[i] = v[i] / l * k * 0.6f;
		} else
			for (i = 0; i < 3; i++)
				f->way[i] *= -0.4f;
	}
	if ((f->ask -= dt) < 0) { /* has the hero gone where it cannot follow? */
		f->ask = 0.5f + 0.3f * chance();
		for (l = 0, i = 0; i < 3; i++)
			l += (f->at[i] - home[i]) * (f->at[i] - home[i]);
		if (solidAt(f->at, roof) || (l > n[S_RADIUS] * n[S_RADIUS] * 1.2f && freeWay(chest, f->at, roof) < 1))
			f->lost += 0.65f;
		else
			f->lost = 0;
	}
}
/* where a new one begins: at the edge, but on this side of the walls */
static int flyPlace(Fly *f, const float *n, const float *home)
{
	float chest[3] = { home[0], home[1] + 1, home[2] }, to[3], l, t;
	u32 i;
	newAim(f, n);
	for (l = 0, i = 0; i < 3; i++) {
		to[i] = home[i] + f->to[i] * (i == 1 ? 1 : 1.5f);
		l += (to[i] - chest[i]) * (to[i] - chest[i]);
	}
	l = root(l) + 1e-4f;
	t = freeWay(chest, to, home[1] + ROOF);
	if (t < 1)
		t -= 0.35f / l;
	if (t * l < 0.7f)
		return 0;
	for (i = 0; i < 3; i++)
		f->at[i] = f->safe[i] = chest[i] + (to[i] - chest[i]) * t;
	return 1;
}

static void flyOn(Fly *f, const float *n, const float *home, float dt, u32 kind, u32 kinds, int ground)
{
	float d[3], l, want, k, wild = n[S_FLUTTER], before[3];
	u32 i;
	for (l = 0, i = 0; i < 3; i++)
		l += (f->at[i] - home[i]) * (f->at[i] - home[i]);
	l = root(l);
	if (!(l < n[S_RADIUS] * 2 + 14)) { /* new, or left behind: it comes from the edge */
		f->in = 0;
		if (!solidKnown() || !flyPlace(f, n, home)) { /* another try with the next picture */
			f->at[1] = 1e9f;
			return;
		}
		f->look = f->ask = f->lost = 0;
		f->way[0] = chance() - 0.5f; f->way[1] = 0; f->way[2] = chance() - 0.5f;
		f->seed = kinds ? ((float)(kind % kinds) + 0.02f + 0.96f * chance()) / (float)kinds : chance(); /* some of each */
		f->beat = chance() * 6;
		freeAim(f, n, home, 3);
		l = 0;
		f->mode = FLIES;
		f->sat = f->lay = 0;
		f->wish = n[S_LAND] > 0 ? sitWish(n) * 0.6f * chance() : 0;
	}
	if (f->lost > 1.9f && (f->in -= dt * 1.5f) <= 0) { /* it is gone, and comes back where the hero is */
		f->in = 0;
		f->at[1] = 1e9f;
		return;
	}
	if (!(f->lost > 1.9f))
		f->in = f->in + dt > 1 ? 1 : f->in + dt;
	memcpy(before, f->at, 12);
	if (n[S_LAND] > 0 && seatOn(f, n, home, dt, ground)) {
		if (f->mode != SITS)
			flyGuard(f, n, home, dt, before);
		else
			memcpy(f->safe, f->at, 12), f->lost = 0;
		if (f->beat > 6283.1853f)
			f->beat -= 6283.1853f;
		return;
	}
	if ((f->next -= dt) < 0)
		freeAim(f, n, home, 2);
	want = n[S_SPEED] * (0.75f + 0.5f * f->seed) + (l > n[S_RADIUS] * 1.3f ? (l - n[S_RADIUS] * 1.3f) * 2.6f : 0); /* who runs is caught up with */
	want = want > 14 ? 14 : want;
	for (l = 0, i = 0; i < 3; i++) {
		d[i] = home[i] + f->to[i] - f->at[i];
		l += d[i] * d[i];
	}
	l = root(l) + 0.001f;
	if (l < 0.3f)
		f->next = 0;
	k = 3 * dt > 1 ? 1 : 3 * dt;
	for (i = 0; i < 3; i++) {
		f->way[i] += (d[i] / l * want - f->way[i]) * k + (chance() - 0.5f) * (6 + want) * wild * k * (i == 1 ? 1.2f : 1);
		f->at[i] += f->way[i] * dt;
	}
	if ((f->rest -= dt) < -1.5f - 5 * f->seed) /* now and then they glide */
		f->rest = 0.15f + 0.35f * chance();
	f->beat += dt * n[S_FLAP] * 6.2831853f * (f->rest > 0 ? 0.12f : 0.85f + 0.3f * f->seed);
	if (f->beat > 6283.1853f)
		f->beat -= 6283.1853f;
	f->at[1] += sine(f->beat) * dt * 0.35f * wild; /* each beat lifts them a little */
	l = home[1] + (n[S_LOW] < 0.2f ? n[S_LOW] : 0.2f) - f->at[1];
	if (l > 0)
		f->at[1] += l * k; /* not into the ground */
	flyGuard(f, n, home, dt, before);
}

typedef struct { float p[4], a[4], b[4]; } Corner;
static float flySlot; /* as birdSlot below */
static u32 paper(Corner *c, const float *mid, const float *l, const float *w, float l0, float l1, float w0, float w1, float body, float side, const Fly *f, float seen)
{
	/* a piece from l0 to l1 along l, and from w0 to w1 along w */
	static const BYTE order[6] = { 0, 1, 2, 2, 1, 3 };
	Corner q[4];
	float up[3], r[3], shade;
	u32 i, k;
	up[0] = l[1] * w[2] - l[2] * w[1]; up[1] = l[2] * w[0] - l[0] * w[2]; up[2] = l[0] * w[1] - l[1] * w[0];
	shade = 0.72f + 0.28f * (up[1] < 0 ? -up[1] : up[1]) / root(along(up, up) + 1e-9f);
	for (i = 0; i < 4; i++) {
		float x = i & 1 ? w1 : w0, y = i & 2 ? l1 : l0;
		for (k = 0; k < 3; k++)
			r[k] = mid[k] + l[k] * y + w[k] * x - eye.at[k];
		q[i].p[3] = along(r, eye.f);
		if (!(q[i].p[3] > 0.15f && q[i].p[3] < 60))
			return 0;
		q[i].p[0] = along(r, eye.r) / now.x; q[i].p[1] = along(r, eye.u) / now.y;
		q[i].p[2] = now.a * q[i].p[3] + now.b;
		q[i].a[0] = i & 1; q[i].a[1] = i & 2 ? 1 : 0; q[i].a[2] = body; q[i].a[3] = f->seed;
		q[i].b[0] = shade; q[i].b[1] = seen; q[i].b[2] = side; q[i].b[3] = flySlot;
	}
	for (i = 0; i < 6; i++)
		c[i] = q[order[i]];
	return 6;
}

static u32 flyDrawn(Corner *c, const Fly *f, const float *n, float shown, int body, int whole)
{
	float l[3], s[3], u[3], w[3], e[3], k, open, size = n[S_SIZE] / 100 * (0.8f + 0.4f * part1(f->seed * 7.13)), seen = shown * f->in;
	u32 i, j, m = 0;
	int side, first;
	k = root(f->way[0] * f->way[0] + f->way[2] * f->way[2]);
	if (k < 0.01f) {
		l[0] = 0; l[2] = 1;
	} else {
		l[0] = f->way[0] / k; l[2] = f->way[2] / k;
	}
	if (f->sat > 0 && k < 0.05f) { /* it keeps looking there */
		l[0] = f->head[0]; l[2] = f->head[2];
		if ((k = root(l[0] * l[0] + l[2] * l[2])) > 0.05f) {
			l[0] /= k; l[2] /= k;
		} else {
			l[0] = 0; l[2] = 1;
		}
	}
	s[0] = l[2]; s[1] = 0; s[2] = -l[0];
	l[1] = (0.35f + 0.25f * sine(f->beat + 2)) * (n[S_FLUTTER] < 1 ? n[S_FLUTTER] : 1); /* the head a little higher */
	k = root(along(l, l));
	for (i = 0; i < 3; i++)
		l[i] /= k;
	if (f->sat > 0) { /* and lies on what it sits on */
		for (i = 0; i < 3; i++)
			l[i] += (f->head[i] - l[i]) * f->sat;
		w[0] = f->up[1] * f->head[2] - f->up[2] * f->head[1]; w[1] = f->up[2] * f->head[0] - f->up[0] * f->head[2]; w[2] = f->up[0] * f->head[1] - f->up[1] * f->head[0];
		for (i = 0; i < 3; i++)
			s[i] += (w[i] - s[i]) * f->sat;
		k = root(along(l, l)) + 1e-6f;
		for (i = 0; i < 3; i++)
			l[i] /= k;
		k = along(s, l);
		for (i = 0; i < 3; i++)
			s[i] -= l[i] * k;
		k = root(along(s, s)) + 1e-6f;
		for (i = 0; i < 3; i++)
			s[i] /= k;
	}
	u[0] = l[1] * s[2] - l[2] * s[1]; u[1] = l[2] * s[0] - l[0] * s[2]; u[2] = l[0] * s[1] - l[1] * s[0];
	for (k = 0, i = 0; i < 3; i++) {
		e[i] = eye.at[i] - f->at[i];
		k += e[i] * e[i];
	}
	k = (root(k) - 0.4f) * 2; /* not into the eye */
	seen *= k < 0 ? 0 : k > 1 ? 1 : k;
	if (seen < 0.02f)
		return 0;
	open = n[S_RAISE] + n[S_SWING] * sine(f->beat);
	open += (0.16f + 0.86f * n[S_FOLD] + (0.05f + 0.32f * n[S_FOLD]) * sine(f->beat) - open) * f->sat; /* flat as a moth, or closed as a butterfly */
	first = along(s, e) * sine(open + 1.5707963f) > 0 ? -1 : 1; /* the wing that is farther away */
	for (i = 0; i < 2; i++) {
		side = i ? -first : first;
		for (j = 0; j < 3; j++)
			w[j] = s[j] * (float)side * sine(open + 1.5707963f) + u[j] * sine(open);
		m += paper(c + m, f->at, l, w, n[S_FRONT] * size, n[S_BACK] * size, body ? 0.02f * size : 0, size, 0, (float)side, f, seen);
	}
	if (!body && !whole) /* it is a part of the picture of the wings */
		return m;
	w[0] = l[1] * e[2] - l[2] * e[1]; w[1] = l[2] * e[0] - l[0] * e[2]; w[2] = l[0] * e[1] - l[1] * e[0]; /* it turns its side to the viewer */
	k = root(along(w, w) + 1e-9f);
	for (i = 0; i < 3; i++)
		w[i] /= k;
	if (whole) /* the middle of the picture; the right side of it is on the right, seen from above */
		return m + paper(c + m, f->at, l, w, n[S_FRONT] * size, n[S_BACK] * size, 0.36f * size, -0.36f * size, 1, 0, f, seen);
	return m + paper(c + m, f->at, l, w, 0.42f * size, -0.4f * size, -0.075f * size, 0.075f * size, 1, 0, f, seen);
}

/* --------------------------------------------------------------- birds */
/* A swarm with "Birds" in its shader is made of these. They come in flocks, land
   near the heroes, hop about and peck, fly off when somebody comes too close, and
   are back after a while. Where the ground is, and what is in the way, is asked
   of the game, with the function that keeps its cameras out of walls. */
static void cross(const float *a, const float *b, float *to)
{
	to[0] = a[1] * b[2] - a[2] * b[1]; to[1] = a[2] * b[0] - a[0] * b[2]; to[2] = a[0] * b[1] - a[1] * b[0];
}
static int unit(float *v)
{
	float l = root(along(v, v));
	u32 i;
	if (!(l > 1e-5f))
		return 0;
	for (i = 0; i < 3; i++)
		v[i] /= l;
	return 1;
}

#define FLOCKS 5
#define BIRD_CORNERS 440
enum { GONE, COMES, STANDS, LEAVES };
typedef struct { float at[3], way[3], to[3], from[3], yaw, face, pitch, roll, beat, open, turn, look, nod, seed, in, t, hop, high, steer, lay; int mode, hops, asked, out; float ask, rise; } Bird;
static struct { float spot[3], from[3], t, seed; int there, fresh, told; } flock[SWARMS][FLOCKS];
static u32 noSpot[5];                 /* why no place was found: no ground, too low or high, not level, behind something, no way from the sky */
static Bird birds[SWARMS][BIRD_MOST];
static const void *clearWay;
static int groundKnown;               /* 1 yes, -1 the game does not tell */

static void findWay(void)
{
	static const unsigned char is[] = { 0x51, 0x53, 0x55, 0x56, 0x8b, 0x74, 0x24, 0x1c, 0x32, 0xdb, 0x57, 0x85, 0xf6, 0x74, 0x04, 0xd9, 0xe8, 0xd9, 0x1e, 0x8b, 0x68, 0x38, 0x85, 0xed, 0x74, 0x22 };
	const unsigned char *b = (const unsigned char *)exe, *h = b + *(const u32 *)(b + 0x3c), *p;
	u32 all = *(const u32 *)(h + 0x50), i, k, n = *(const u32 *)(h + 0x1c), from = *(const u32 *)(h + 0x2c);
	if (from > all || n > all - from || n < 64)
		return;
	for (p = b + from, i = 0; i < n - sizeof is; i++, p++) {
		if (*p != 0x51)
			continue;
		for (k = 1; k < sizeof is && p[k] == is[k]; k++)
			;
		if (k == sizeof is) {
			clearWay = p;
			return;
		}
	}
}

/* is something between two places, and at which part of the way? */
static int hits(const float *from, const float *to, float *part)
{
	static u32 nobody[32]; /* for a camera there it would leave out who is seen */
	u32 a = (u32)(UINT_PTR)nobody, c, d;
	*part = 1;
	if (!clearWay)
		return 0;
	__asm__ volatile("pushl %3\n\tpushl %4\n\tpushl %5\n\tcall *%6" : "+a"(a), "=&c"(c), "=&d"(d) : "S"(part), "D"(to), "b"(from), "m"(clearWay)
			 : "memory", "cc", "st", "st(1)", "st(2)", "st(3)", "st(4)", "st(5)", "st(6)", "st(7)");
	return (a & 255) != 0 && *part >= 0 && *part <= 1;
}
static int hitsAt(float x, float y, float z, float x2, float y2, float z2)
{
	float a[3] = { x, y, z }, b[3] = { x2, y2, z2 }, part;
	return hits(a, b, &part);
}
/* the ground below, from a little above y to below it */
static int groundAt(float x, float z, float y, float up, float down, float *is)
{
	float a[3] = { x, y + up, z }, b[3] = { x, y - down, z }, part;
	if (!hits(a, b, &part) || part <= 0)
		return 0;
	*is = y + up - part * (up + down);
	return 1;
}

static float turned(float a) { return a > 3.14159265f ? a - 6.2831853f : a < -3.14159265f ? a + 6.2831853f : a; }
static float cosine(float v) { return sine(v + 1.5707963f); }
static float towards(float x, float z)
{
	__asm__("fpatan" : "+t"(z) : "u"(x) : "st(1)"); /* the angle of x over z */
	return z;
}
static float near1(float v, float to, float k) { return v + (to - v) * (k > 1 ? 1 : k); }

/* A place for a flock: level, with nothing between it and the hero, and with a
   free way from the sky. One try for a picture. */
static int findSpot(u32 s, u32 f, const float *n, const float *hero, const float *fast, const float *before)
{
	float a = (chance() + chance() - 1) * (chance() < 0.85f ? 0.75f : 3.14f), r = n[S_SHY] + 1.3f + chance() * chance() * (n[S_RADIUS] > n[S_SHY] + 2 ? n[S_RADIUS] - n[S_SHY] - 1.3f : 0.7f);
	float home[3] = { hero[0] + fast[0] * 1.6f, hero[1], hero[2] + fast[1] * 1.6f }; /* where they are going */
	float x = eye.f[0] * cosine(a) + eye.f[2] * sine(a), z = eye.f[2] * cosine(a) - eye.f[0] * sine(a), l = root(x * x + z * z), y, y2, b, p[3];
	u32 i;
	if (!(l > 0.05f))
		return 0;
	p[0] = home[0] + x / l * r; p[2] = home[2] + z / l * r;
	if (!groundAt(p[0], p[2], home[1], 2, 2, &y))
		return noSpot[0]++, 0;
	if (y < before[0] - 0.4f || y > before[1] + 1.2f) /* lower than anybody stood is often water */
		return noSpot[1]++, 0;
	p[1] = y;
	for (i = 0; i < 4; i++)
		if (!groundAt(p[0] + (i & 1 ? 0.7f : -0.7f), p[2] + (i & 2 ? 0.7f : -0.7f), y, 0.8f, 0.8f, &y2) || y2 - y > 0.35f || y - y2 > 0.35f)
			return noSpot[2]++, 0;
	if (hitsAt(hero[0], hero[1] + 1.3f, hero[2], p[0], y + 0.5f, p[2]))
		return noSpot[3]++, 0;
	b = chance() * 6.2831853f;
	for (i = 0; i < 3; i++)
		flock[s][f].spot[i] = p[i];
	flock[s][f].from[0] = p[0] + sine(b) * 18; flock[s][f].from[1] = y + 10; flock[s][f].from[2] = p[2] + cosine(b) * 18;
	if (hitsAt(p[0], y + 0.6f, p[2], flock[s][f].from[0], flock[s][f].from[1], flock[s][f].from[2]))
		return noSpot[4]++, 0;
	x = y + 1.5f; /* what lies flat up there is a roof */
	p[1] = y + 0.35f;
	if (solidAt(p, x))
		return noSpot[3]++, 0;
	for (i = 0; i < 5; i++) { /* nobody lands below one: it is all around, as far as is known */
		float up[3] = { p[0] + (i == 1 ? 0.7f : i == 2 ? -0.7f : 0), y + 0.6f, p[2] + (i == 3 ? 0.7f : i == 4 ? -0.7f : 0) }, top[3] = { up[0], y + 6.5f, up[2] };
		if (freeWay(up, top, x) < 1)
			return noSpot[4]++, 0;
	}
	for (i = 0; i < 9; i++) /* also where the ceiling is high */
		if (lidOver(p[0] + (float)(i % 3) - 1, y + 1, p[2] + (float)(i / 3) - 1))
			return noSpot[4]++, 0;
	p[1] = y + 0.6f;
	if (solidWay(p, flock[s][f].from, x) < 1 || !lidOpen(p, flock[s][f].from))
		return noSpot[4]++, 0;
	return 1;
}

/* is there a way down for this one? It comes in a bow */
static int bowFree(const float *from, const float *to)
{
	float mid[3] = { (from[0] + to[0]) / 2, (from[1] + to[1]) / 2 + 0.8f, (from[2] + to[2]) / 2 }, end[3] = { to[0], to[1] + 0.6f, to[2] };
	return lidOpen(from, mid) && lidOpen(mid, end) && freeWay(from, mid, to[1] + 1.5f) >= 1 && freeWay(mid, end, to[1] + 1.5f) >= 1;
}
/* The direction in which a bird gets the furthest, near the one it wants. out: it cannot get away, and fades. */
static void wayOut(Bird *b)
{
	float best = -1, face = b->face, side = b->steer < 0 ? -1.0f : 1.0f, to[3], t, roof = b->at[1] + 0.5f;
	u32 i, k;
	for (i = 0; i < 14; i++) {
		float a = b->face + side * (i & 2 ? -1.0f : 1.0f) * (float)(i / 4) * 0.8f, climb = i & 1 ? 0.95f : 0.42f; /* low, or steeply up */
		to[0] = b->at[0] + sine(a) * 7; to[1] = b->at[1] + 7 * climb; to[2] = b->at[2] + cosine(a) * 7;
		t = freeWay(b->at, to, roof);
		if (t > best + 0.05f) {
			best = t;
			face = a;
			b->rise = climb;
		}
		if (t >= 1)
			break;
	}
	for (k = 0; k < 4 && (face > 3.1415927f || face < -3.1415927f); k++)
		face = turned(face);
	b->face = face;
	b->out = best < 0.5f;
	b->steer *= best < 1 ? 0.15f : 1; /* there is not much room */
}

static void takeOff(Bird *b, const float *home, float later)
{
	float x = b->at[0] - home[0], z = b->at[2] - home[2];
	b->t = b->hop > 0 && b->mode == STANDS ? 0 : later; /* nobody waits in the middle of a hop */
	b->mode = LEAVES;
	b->steer = 0;
	b->hop = 0;
	b->face = towards(x, z) + (chance() - 0.5f) * 1.3f;
}

static int wallAt(const float *p, float up)
{
	float q[3] = { p[0], p[1] + up, p[2] };
	return solidAt(q, 1e9f);
}

static void birdOn(Bird *b, u32 s, u32 f, const float *n, float dt)
{
	float l = n[S_SIZE] / 100, stand = 0.27f * l, d[3], k, want, away, *spot = flock[s][f].spot;
	u32 i;
	b->lay = near1(b->lay, b->mode == STANDS ? 1 : 0, dt * (b->mode == STANDS ? 8 : 2)); /* how much the ground that is seen counts */
	b->t -= dt;
	if (b->nod > 0)
		b->nod -= dt;
	if (b->mode == COMES) {
		if (b->t > 0)
			return; /* not all at once */
		b->in = b->in + dt > 1 ? 1 : b->in + dt;
		for (away = 0, i = 0; i < 3; i++) {
			d[i] = b->to[i] + (i == 1 ? stand : 0) - b->at[i];
			away += i == 1 ? 0 : d[i] * d[i];
		}
		away = root(away);
		d[1] += away > 1 ? away * 0.12f : 0; /* down in a bow */
		k = root(along(d, d)) + 1e-4f;
		if ((away < 0.12f && d[1] > -0.12f) || (k < 0.6f && b->t < -20)) {
			b->mode = STANDS;
			for (i = 0; i < 3; i++)
				b->at[i] = b->to[i] + (i == 1 ? stand : 0);
			b->t = 0.4f + chance();
			b->way[0] = b->way[1] = b->way[2] = 0;
			b->face = b->yaw;
			return;
		}
		want = n[S_SPEED] * 7 * (k > 7 ? 1 : 0.13f + 0.87f * k / 7);
		for (i = 0; i < 3; i++)
			b->way[i] = near1(b->way[i], d[i] / k * want, dt * (k < 3 ? 7 : 2.2f));
		b->open = near1(b->open, 1, dt * 6);
		b->beat += dt * 6.2831853f * n[S_FLAP] * (k < 3.5f ? 1.15f : sine(b->t * 1.7f + b->seed * 40) > 0.1f ? 0.95f : 0.05f); /* they glide in between */
		b->pitch = near1(b->pitch, k < 2.5f ? 0.75f : 0, dt * 5);
		b->lay = away < 4 ? 1 - away / 4 : 0;
		if ((b->ask -= dt) < 0) {
			b->ask = 0.1f;
			for (i = 0; i < 3; i++)
				d[i] = b->at[i] + b->way[i] * 0.3f;
			if (away > 1.2f && freeWay(b->at, d, b->to[1] + 1.5f) < 1) { /* it thinks better of it */
				b->mode = LEAVES;
				b->t = b->steer = b->hop = 0;
				b->face = turned(turned(b->yaw + 2.6f));
			}
		}
	} else if (b->mode == LEAVES) {
		if (b->t > 0)
			return;
		if (!b->steer) {
			b->steer = (chance() - 0.5f) * 0.8f;
			b->steer = b->steer ? b->steer : 0.1f;
			b->way[1] = 1.5f;
			b->hop = 0.15f;
			wayOut(b);
		}
		if ((b->hop -= dt) < 0) { /* is something in the way? */
			b->hop = 0.15f;
			for (i = 0; i < 3; i++)
				d[i] = b->at[i] + b->way[i] * 0.45f;
			if (freeWay(b->at, d, b->at[1] + 0.5f) < 1)
				wayOut(b);
		}
		b->face = turned(b->face + b->steer * dt);
		k = -b->t; /* so long on its way */
		want = n[S_SPEED] * (k < 0.8f ? 3 + 5 * k : 7);
		d[0] = sine(b->face) * 0.86f; d[2] = cosine(b->face) * 0.86f; d[1] = k < 1.2f && b->rise < 0.5f && !b->out ? 0.6f : b->rise * 0.9f;
		for (i = 0; i < 3; i++)
			b->way[i] = near1(b->way[i], d[i] * want, dt * 4.5f);
		b->open = near1(b->open, 1, dt * 14);
		b->beat += dt * 6.2831853f * n[S_FLAP] * (k < 1.5f ? 1.35f : 1);
		b->pitch = near1(b->pitch, k < 0.8f ? 0.7f : 0.3f, dt * 6);
		for (away = 0, i = 0; i < 3; i++)
			away += (b->at[i] - eye.at[i]) * (b->at[i] - eye.at[i]);
		if (k > 9 || away > 40 * 40 || (b->out && k > 0.35f)) {
			b->in -= dt * (b->out ? 2.5f : 1.2f);
			if (b->in <= 0)
				b->mode = GONE;
		}
	}
	if (b->mode != STANDS) {
		for (i = 0; i < 3; i++)
			d[i] = b->at[i] + b->way[i] * dt;
		k = b->mode == COMES ? b->to[1] + 1.5f : b->at[1] + 0.5f;
		if ((b->mode == LEAVES || (d[0] - b->to[0]) * (d[0] - b->to[0]) + (d[2] - b->to[2]) * (d[2] - b->to[2]) > 1) && solidAt(d, k) && !solidAt(b->at, k)) {
			for (i = 0; i < 3; i++) /* never through it, whatever happens */
				b->way[i] *= -0.2f;
			if (b->mode == LEAVES)
				b->hop = 0;
		} else
			memcpy(b->at, d, 12);
		if (b->mode == COMES && b->at[1] < b->to[1] + stand)
			b->at[1] = b->to[1] + stand;
		if (b->way[0] * b->way[0] + b->way[2] * b->way[2] > 0.04f) {
			k = turned(towards(b->way[0], b->way[2]) - b->yaw);
			b->yaw = turned(b->yaw + k * (dt * 6 > 1 ? 1 : dt * 6));
			b->roll = near1(b->roll, k > 0.6f ? 0.6f : k < -0.6f ? -0.6f : k, dt * 5);
		}
		b->look = near1(b->look, 0, dt * 5);
		return;
	}
	/* on the ground */
	b->in = b->in + dt > 1 ? 1 : b->in + dt;
	b->open = near1(b->open, 0, dt * 9);
	b->roll = near1(b->roll, 0, dt * 9);
	b->pitch = near1(b->pitch, b->nod > 0 ? -0.55f - 0.4f * sine(b->nod * 21) : 0.42f, dt * 16);
	b->look = near1(b->look, b->nod > 0 ? 0 : b->turn, dt * 14); /* their heads turn in jerks */
	b->yaw = turned(b->yaw + turned(b->face - b->yaw) * (dt * 13 > 1 ? 1 : dt * 13));
	if (b->hop > 0) {
		b->hop -= dt / (n[S_WALK] >= 0.5f ? 0.3f : 0.17f);
		k = b->hop > 0 ? 1 - b->hop : 1;
		for (i = 0; i < 3; i++)
			b->at[i] = b->from[i] + (b->to[i] - b->from[i]) * k + (i == 1 ? stand + b->high * 4 * k * (1 - k) : 0);
		if (n[S_WALK] >= 0.5f)
			b->look = 0;
		if (b->hop <= 0) {
			b->hop = 0;
			b->t = b->hops > 0 ? (n[S_WALK] >= 0.5f ? 0.02f : 0.05f + 0.08f * chance()) : 0.25f + 1.6f * chance();
		}
		return;
	}
	if (b->t > 0)
		return;
	k = chance();
	if (b->hops <= 0 && k < 0.33f) { /* pecks */
		b->nod = 0.55f + 0.6f * chance();
		b->turn = 0;
		b->t = b->nod + 0.2f + 0.6f * chance();
		return;
	}
	if (b->hops <= 0 && k < 0.6f) { /* looks around */
		b->turn = (chance() - 0.5f) * 2.2f;
		if (chance() < 0.3f)
			b->face = turned(b->face + (chance() - 0.5f) * 2);
		b->t = 0.3f + 1.1f * chance();
		return;
	}
	if (b->hops <= 0) {
		b->hops = 1 + (int)(chance() * (n[S_WALK] >= 0.5f ? 7 : 4));
		d[0] = b->at[0] - spot[0]; d[2] = b->at[2] - spot[2];
		b->face = d[0] * d[0] + d[2] * d[2] > 1.5f ? towards(-d[0], -d[2]) + (chance() - 0.5f) : turned(b->face + (chance() - 0.5f) * 2.4f);
		b->turn = 0;
	}
	b->hops--;
	want = l * (n[S_WALK] >= 0.5f ? 0.35f : 0.6f + 0.7f * chance());
	for (i = 0; i < 3; i++)
		b->from[i] = b->at[i] - (i == 1 ? stand : 0);
	b->to[0] = b->from[0] + sine(b->face) * want; b->to[2] = b->from[2] + cosine(b->face) * want;
	if (!groundAt(b->to[0], b->to[2], b->from[1], 0.35f, 0.35f, &b->to[1]) || wallAt(b->to, 0.3f) || hitsAt(b->from[0], b->from[1] + 0.2f, b->from[2], b->to[0], b->to[1] + 0.2f, b->to[2])) {
		b->hops = 0; /* there is an edge, or a wall */
		b->face = turned(b->face + 2.2f);
		b->t = 0.2f;
		return;
	}
	b->high = n[S_WALK] >= 0.5f ? 0 : l * (0.18f + 0.15f * chance());
	b->hop = 1;
}

/* From here on it is about how they look. A corner is so far in front of the
   middle, to the right and above, in lengths of the bird. */
typedef struct { float l[3], s[3], u[3], at[3], size; } Frame;
static void spot3(const Frame *f, float a, float b, float c, float *to)
{
	u32 i;
	for (i = 0; i < 3; i++)
		to[i] = f->at[i] + (f->l[i] * a + f->s[i] * b + f->u[i] * c) * f->size;
}
static void turnBy(const float *a, const float *b, float by, float *x, float *y) /* two directions around the third */
{
	float s = sine(by), c = cosine(by);
	u32 i;
	for (i = 0; i < 3; i++) {
		float p = a[i], q = b[i];
		x[i] = p * c + q * s;
		y[i] = q * c - p * s;
	}
}
static float birdSlot;                /* which bird that is, and how much of the way to the ground that is seen it goes */
static struct { int on; float from[3], way[3]; } tilt; /* for who is long, and lies along the ground */
static int corner(Corner *c, const float *at, float u, float v, float part, float seed, float light, float seen, float side)
{
	float r[3];
	u32 k;
	for (k = 0; k < 3; k++)
		r[k] = at[k] - eye.at[k];
	c->p[3] = along(r, eye.f);
	if (!(c->p[3] > 0.12f && c->p[3] < 90))
		return 0;
	c->p[0] = along(r, eye.r) / now.x; c->p[1] = along(r, eye.u) / now.y; c->p[2] = now.a * c->p[3] + now.b;
	c->a[0] = u; c->a[1] = v; c->a[2] = part; c->a[3] = seed;
	c->b[0] = light; c->b[1] = seen; c->b[2] = side; c->b[3] = birdSlot;
	if (tilt.on) { /* how far it is from the one place, whose ground is looked at, to the other */
		float t = ((at[0] - tilt.from[0]) * tilt.way[0] + (at[2] - tilt.from[2]) * tilt.way[2]);
		t = (t + 0.25f) * 31.5f;
		c->b[3] += BIRD_MOST * (float)(1 + (int)(t < 0 ? 0 : t > 63 ? 63 : t + 0.5f));
	}
	return 1;
}
static float lightOn(const float *n) /* from above, and a little from the side of the viewer */
{
	float l = root(along(n, n) + 1e-12f), a = n[1] / l, b = -along(n, eye.f) / l;
	return 0.66f + 0.26f * a + 0.12f * (b < 0 ? -b : b);
}
/* four places, one after the other around; u and v at the first and at the third */
static u32 pane(Corner *c, float (*p)[3], const float *u, const float *v, float part, float seed, float seen, float side, float light)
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
		if (!corner(q + i, p[i], u[i], v[i], part, seed, light, seen, side))
			return 0;
	for (i = 0; i < 6; i++)
		c[i] = q[order[i]];
	return 6;
}

static struct { u32 n, pictures, any; float large, most; } birdSeen;
static u32 birdDrawn(Corner *c, const Bird *b, const float *n, float shown)
{
	/* from the tail to the beak: how far in front, how high, how thick */
	static const float body[10][3] = { { -0.27f, 0.01f, 0.003f }, { -0.18f, 0, 0.072f }, { -0.05f, -0.005f, 0.112f }, { 0.07f, 0, 0.112f }, { 0.155f, 0.04f, 0.084f },
		{ 0.205f, 0.085f, 0.077f }, { 0.262f, 0.103f, 0.077f }, { 0.31f, 0.093f, 0.045f }, { 0.325f, 0.088f, 0.024f }, { 0.4f, 0.075f, 0.003f } };
	static const float ends[4] = { 0, 1, 1, 0 }, sides[4] = { 0, 0, 1, 1 };
	enum { AROUND = 7 };
	Frame f, h;
	float ring[10][AROUND + 1][3], bright[10][AROUND + 1], q[4][3], e[3], k, seen = shown * b->in, x, y, o = b->open, floor_ = b->to[1];
	Corner w[4];
	u32 i, j, m = 0;
	int side;
	if (b->mode == GONE || b->in <= 0)
		return 0;
	for (k = 0, i = 0; i < 3; i++) {
		e[i] = b->at[i] - eye.at[i];
		k += e[i] * e[i];
	}
	k = (root(k) - 0.35f) * 3;
	seen *= k < 0 ? 0 : k > 1 ? 1 : k;
	if (seen < 0.02f || along(e, eye.f) < 0.1f)
		return 0;
	k = along(e, eye.f);
	x = along(e, eye.r) / now.x / k; y = along(e, eye.u) / now.y / k;
	if (x > -1 && x < 1 && y > -1 && y < 1) { /* for the log */
		x = n[S_SIZE] / 100 / now.x / k * 0.5f * (float)screenW;
		birdSeen.n++;
		birdSeen.large = birdSeen.large > x ? birdSeen.large : x;
	}
	f.size = n[S_SIZE] / 100 * (0.92f + 0.16f * part1(b->seed * 7.13));
	x = sine(b->yaw); y = cosine(b->yaw);
	f.l[0] = x * cosine(b->pitch); f.l[1] = sine(b->pitch); f.l[2] = y * cosine(b->pitch);
	f.u[0] = -x * sine(b->pitch); f.u[1] = cosine(b->pitch); f.u[2] = -y * sine(b->pitch);
	f.s[0] = y; f.s[1] = 0; f.s[2] = -x;
	turnBy(f.s, f.u, -b->roll, f.s, f.u);
	for (i = 0; i < 3; i++)
		f.at[i] = b->at[i];
	f.at[1] += o * 0.035f * f.size * sine(b->beat + 2.6f); /* each beat lifts it */
	/* the head stays level and looks where it wants */
	h = f;
	turnBy(f.l, f.u, -b->pitch * (b->nod > 0 ? -0.35f : 0.8f), h.l, h.u);
	turnBy(h.l, h.s, b->look, h.l, h.s);
	spot3(&f, 0.13f, 0, 0.035f, h.at);
	for (i = 0; i < 10; i++)
		for (j = 0; j <= AROUND; j++) {
			float a = (float)j / AROUND * 6.2831853f, up = cosine(a), out = sine(a), r = body[i][2], to[3];
			const Frame *g = i > 4 ? &h : &f;
			u32 t;
			if (i > 4)
				spot3(g, body[i][0] - 0.13f, out * r, body[i][1] - 0.035f + up * r, ring[i][j]);
			else
				spot3(g, body[i][0], out * r * 0.94f, body[i][1] + up * r, ring[i][j]);
			for (t = 0; t < 3; t++)
				to[t] = g->s[t] * out + g->u[t] * up;
			bright[i][j] = lightOn(to);
		}
	for (i = 0; i < 9; i++)
		for (j = 0; j < AROUND; j++) {
			static const BYTE order[6] = { 0, 1, 2, 0, 2, 3 };
			for (k = 1, side = 0; side < 4; side++) {
				u32 a = i + (side == 1 || side == 2), d = j + (side >= 2);
				if (!corner(w + side, ring[a][d], (float)d / AROUND, 1 - (float)a / 9, 1, b->seed, bright[a][d], seen, 0))
					k = 0;
			}
			for (side = 0; side < 6 && k > 0; side++)
				c[m++] = w[order[side]];
		}
	/* the tail, wide while it brakes */
	x = 0.04f + 0.075f * o * (b->mode == COMES ? 1 : 0.6f);
	spot3(&f, -0.22f, -0.03f, 0.03f, q[0]); spot3(&f, -0.22f, 0.03f, 0.03f, q[1]); spot3(&f, -0.52f, x, 0.015f, q[2]); spot3(&f, -0.52f, -x, 0.015f, q[3]);
	m += pane(c + m, q, ends, sides, 2, b->seed, seen, 0, 0);
	/* wings: two pieces each, folded along the body or spread */
	x = n[S_RAISE] + n[S_SWING] * sine(b->beat); y = x + 0.75f * n[S_SWING] * sine(b->beat - 1.1f);
	for (side = -1; side <= 1; side += 2) {
		static const float shut[6][3] = { { 0.13f, 0.085f, 0.055f }, { 0.08f, 0.118f, -0.055f }, { -0.1f, 0.095f, 0.065f }, { -0.12f, 0.108f, -0.035f }, { -0.38f, 0.025f, 0.045f }, { -0.36f, 0.035f, 0.02f } };
		static const float wide[6][3] = { { 0.13f, 0.06f, 0.05f }, { -0.1f, 0.06f, 0.04f }, { 0.16f, 0.34f, 0.05f }, { -0.09f, 0.33f, 0.05f }, { 0.0f, 0.68f, 0.05f }, { -0.09f, 0.62f, 0.05f } };
		float p[6][3], s = (float)side;
		for (i = 0; i < 6; i++) {
			float out = wide[i][1], up = wide[i][2], a = i < 2 ? 0 : x;
			if (i >= 2) { /* the arm beats, and the hand comes after it */
				float r = 0.28f;
				out = 0.06f + r * cosine(a); up = 0.05f + r * sine(a);
				if (i >= 4) {
					out += (wide[i][1] - 0.34f) * cosine(y); up += (wide[i][1] - 0.34f) * sine(y);
				}
			}
			spot3(&f, shut[i][0] + (wide[i][0] - shut[i][0]) * o, s * (shut[i][1] + (out - shut[i][1]) * o), shut[i][2] + (up - shut[i][2]) * o, p[i]);
		}
		for (j = 0; j < 2; j++) {
			float u[4] = { 0.5f * (float)j, 0.5f + 0.5f * (float)j, 0.5f + 0.5f * (float)j, 0.5f * (float)j };
			for (i = 0; i < 3; i++) {
				q[0][i] = p[2 * j][i]; q[1][i] = p[2 * j + 2][i]; q[2][i] = p[2 * j + 3][i]; q[3][i] = p[2 * j + 1][i];
			}
			m += pane(c + m, q, u, sides, 0, b->seed, seen, s, 0);
		}
	}
	if (o < 0.6f || (b->mode == COMES && b->pitch > 0.3f)) /* legs, turned to the viewer */
		for (side = -1; side <= 1; side += 2) {
			float top[3], foot[3], r[3];
			spot3(&f, -0.02f, 0.045f * (float)side, -0.09f, top);
			for (i = 0; i < 3; i++)
				foot[i] = b->at[i] + (f.s[i] * 0.05f * (float)side) * f.size;
			foot[0] += sine(b->yaw) * 0.03f * f.size; foot[2] += cosine(b->yaw) * 0.03f * f.size;
			foot[1] = b->at[1] - 0.265f * n[S_SIZE] / 100;
			r[0] = eye.r[0] * 0.011f * f.size; r[1] = eye.r[1] * 0.011f * f.size; r[2] = eye.r[2] * 0.011f * f.size;
			for (i = 0; i < 3; i++) {
				q[0][i] = top[i] - r[i]; q[1][i] = foot[i] - r[i]; q[2][i] = foot[i] + r[i]; q[3][i] = top[i] + r[i];
			}
			m += pane(c + m, q, ends, sides, 3, b->seed, seen, (float)side, 0.8f);
			for (i = 0; i < 3; i++) { /* toes */
				float ahead = (i == 0 ? sine(b->yaw) : i == 2 ? cosine(b->yaw) : 0) * f.size, aside = f.s[i] * f.size, up = i == 1 ? 0.012f * f.size : 0;
				q[0][i] = foot[i] - ahead * 0.035f + up; q[1][i] = foot[i] + ahead * 0.06f - aside * 0.035f + up;
				q[2][i] = foot[i] + ahead * 0.08f + up; q[3][i] = foot[i] + ahead * 0.06f + aside * 0.035f + up;
			}
			m += pane(c + m, q, ends, sides, 3, b->seed, seen, (float)side, 0.8f);
		}
	k = b->at[1] - floor_ - 0.27f * n[S_SIZE] / 100; /* a soft shadow below, fainter the higher it is */
	if (b->mode == STANDS)
		k = b->hop > 0 ? b->high * 4 * b->hop * (1 - b->hop) : 0;
	if (k < 1.5f && b->mode != LEAVES) {
		float r = (0.3f + 0.35f * o) * f.size + k * 0.1f, fy = b->mode == STANDS && b->hop > 0 ? b->from[1] + (b->to[1] - b->from[1]) * (1 - b->hop) : floor_;
		for (i = 0; i < 4; i++) {
			float a = (i == 0 || i == 3 ? -1.0f : 1.0f) * r, d = (i < 2 ? -1.0f : 1.0f) * r;
			q[i][0] = b->at[0] + sine(b->yaw) * a + cosine(b->yaw) * d * 0.7f;
			q[i][1] = fy + 0.012f;
			q[i][2] = b->at[2] + cosine(b->yaw) * a - sine(b->yaw) * d * 0.7f;
		}
		m += pane(c + m, q, ends, sides, 4, b->seed, seen * (k < 0 ? 1 : 1 - k / 1.5f), 0, 1);
	}
	return m;
}

static float heroFast[4], heroGoing[4][2], heroLow[2] = { 1e9f, -1e9f };
static void heroesOn(float (*home)[3], u32 h, float dt) /* once for a picture: how fast the heroes are, and where they stood */
{
	static float old[4][3], look;
	static u32 seen, tries, oldN;
	float *fast = heroFast, (*going)[2] = heroGoing, *low = heroLow, d, y;
	u32 i, j;
	if (seen == frames + 1)
		return;
	seen = frames + 1;
	for (i = 0; i < h; i++) {
		d = i < oldN && dt > 1e-4f ? root((home[i][0] - old[i][0]) * (home[i][0] - old[i][0]) + (home[i][2] - old[i][2]) * (home[i][2] - old[i][2])) / dt : 0;
		fast[i] = near1(fast[i], d < 15 ? d : 0, dt * 6);
		for (j = 0; j < 2; j++)
			going[i][j] = near1(going[i][j], d > 0 && d < 15 ? (home[i][2 * j] - old[i][2 * j]) / dt : 0, dt * 4);
		memcpy(old[i], home[i], 12);
	}
	oldN = h;
	if (home[0][1] < low[0] - 3 || home[0][1] > low[1] + 3 || !(low[0] <= low[1]))
		low[0] = low[1] = home[0][1];
	low[0] = near1(low[0] < home[0][1] ? low[0] : home[0][1], home[0][1], dt * 0.02f);
	low[1] = near1(low[1] > home[0][1] ? low[1] : home[0][1], home[0][1], dt * 0.02f);
	if (!groundKnown && (look -= dt) < 0) { /* does the game know the ground where the hero stands? */
		look = 0.3f;
		if (!clearWay && !tries)
			findWay();
		if (groundAt(home[0][0], home[0][2], home[0][1], 1, 1, &y) && y - home[0][1] < 0.35f && home[0][1] - y < 0.35f) {
			groundKnown = 1;
			say("birds: the ground is known, %d mm from where the hero stands", (int)((y - home[0][1]) * 1000));
		} else if (++tries > 60 || !clearWay) {
			groundKnown = -1;
			say("birds: %s, so none can land", clearWay ? "the game does not say where the ground is" : "how the game finds the ground is not known in this version");
		}
	}
}

static void birdsCount(const char *who) /* for the log: how many were in view, and how large */
{
	birdSeen.pictures++;
	birdSeen.any += birdSeen.n > 0;
	birdSeen.most = birdSeen.most > birdSeen.large ? birdSeen.most : birdSeen.large;
	birdSeen.n = 0;
	birdSeen.large = 0;
	if (birdSeen.pictures >= 900) {
		static u32 lines;
		if (lines++ < 12)
			say("%s: in view in %u of %u pictures, the largest %d points long", who, birdSeen.any, birdSeen.pictures, (int)birdSeen.most);
		memset(&birdSeen, 0, sizeof birdSeen);
	}
}

static u32 birdsDrawn(Corner *c, u32 s, float (*home)[3], u32 h, float dt, float shown)
{
	const float *n = swarm[s].n, *fast = heroFast, *low = heroLow;
	float (*going)[2] = heroGoing;
	u32 i, j, k, m = 0, all = n[S_COUNT] > BIRD_MOST ? BIRD_MOST : (u32)n[S_COUNT], each = n[S_FLOCK] >= 1 ? (u32)n[S_FLOCK] : 5, flocks;
	float d, close;
	flocks = (all + each - 1) / each;
	if (flocks > FLOCKS) {
		flocks = FLOCKS;
		each = (all + FLOCKS - 1) / FLOCKS;
	}
	heroesOn(home, h, dt);
	if (groundKnown != 1)
		return 0;
	for (i = 0; i < flocks; i++) {
		u32 first = i * each, end = first + each > all ? all : first + each, gone = 0, stands = 0;
		int scared = 0;
		float *spot = flock[s][i].spot, *who = home[0];
		for (j = first; j < end; j++) {
			gone += birds[s][j].mode == GONE;
			stands += birds[s][j].mode == STANDS;
		}
		flock[s][i].t -= dt;
		if (gone == end - first) {
			if (flock[s][i].there) { /* the last one is away */
				flock[s][i].there = 0;
				flock[s][i].t = n[S_AWAY] * (0.6f + 0.8f * chance());
			}
			k = i % h; /* around each of the heroes, but only those who are with the first */
			if ((home[k][0] - home[0][0]) * (home[k][0] - home[0][0]) + (home[k][2] - home[0][2]) * (home[k][2] - home[0][2]) > 64)
				k = 0;
			if (flock[s][i].t > 0 || !(dt > 0) || !solidKnown() || !findSpot(s, i, n, home[k], going[k], low)) {
				k = noSpot[0] + noSpot[1] + noSpot[2] + noSpot[3] + noSpot[4];
				if (k >= 900 && k % 900 == 0 && k < 9000)
					say("birds: %u places tried: %u without ground, %u too low or high, %u not level, %u behind something, %u without a way from the sky", k, noSpot[0], noSpot[1], noSpot[2], noSpot[3], noSpot[4]);
				continue;
			}
			flock[s][i].there = 1;
			flock[s][i].told = 0;
			flock[s][i].t = n[S_STAY] * (0.6f + 0.8f * chance());
			flock[s][i].seed = (float)(u32)(chance() * (n[S_SORTS] >= 1 ? n[S_SORTS] : 1));
			for (j = first; j < end; j++) {
				Bird *b = &birds[s][j];
				float a = chance() * 6.2831853f, r = 0.2f + 0.9f * chance();
				memset(b, 0, sizeof *b);
				b->to[0] = spot[0] + sine(a) * r; b->to[2] = spot[2] + cosine(a) * r;
				if (!groundAt(b->to[0], b->to[2], spot[1], 0.8f, 0.8f, &b->to[1]))
					memcpy(b->to, spot, 12);
				for (k = 0; k < 3; k++)
					b->at[k] = flock[s][i].from[k] + (chance() - 0.5f) * 5;
				b->mode = COMES;
				if (!flock[s][i].fresh && !bowFree(b->at, b->to)) {
					memcpy(b->at, flock[s][i].from, 12);
					memcpy(b->to, spot, 12);
					b->to[0] += (chance() - 0.5f) * 0.6f; b->to[2] += (chance() - 0.5f) * 0.6f;
					if (!groundAt(b->to[0], b->to[2], spot[1], 0.5f, 0.5f, &b->to[1]) || !bowFree(b->at, b->to)) {
						b->mode = GONE; /* fewer come this time */
						continue;
					}
				}
				b->t = chance() * 1.4f;
				b->seed = (flock[s][i].seed + 0.02f + 0.96f * chance()) / (n[S_SORTS] >= 1 ? n[S_SORTS] : 1);
				b->yaw = towards(b->to[0] - b->at[0], b->to[2] - b->at[2]);
				b->beat = chance() * 6;
				b->open = 1;
				if (flock[s][i].fresh) { /* the heroes have just come here: these were here before */
					b->mode = STANDS;
					memcpy(b->at, b->to, 12);
					b->at[1] += 0.27f * n[S_SIZE] / 100;
					b->yaw = b->face = turned(a);
					b->open = 0;
					b->lay = 1;
					b->t = 0.5f + 2 * chance();
				}
			}
			flock[s][i].fresh = 0;
			if (!swarm[s].told) {
				swarm[s].told = 1;
				say("birds: %s, %u of them, on their way", swarm[s].title, end - first);
			}
			gone = 0;
		}
		if (stands && !flock[s][i].told) {
			static u32 lines;
			flock[s][i].told = 1;
			d = root((home[0][0] - spot[0]) * (home[0][0] - spot[0]) + (home[0][2] - spot[2]) * (home[0][2] - spot[2]));
			if (lines++ < 15)
				say("birds: %u of %s are on the ground, %d cm from the hero and %d cm higher", stands, swarm[s].title, (int)(d * 100), (int)((spot[1] - home[0][1]) * 100));
		}
		for (close = 1e9f, j = 0; j < h; j++) { /* who runs is feared more */
			d = root((home[j][0] - spot[0]) * (home[j][0] - spot[0]) + (home[j][2] - spot[2]) * (home[j][2] - spot[2]));
			if (d - n[S_SHY] * (0.55f + 0.16f * fast[j]) - 0.6f < close) {
				close = d - n[S_SHY] * (0.55f + 0.16f * fast[j]) - 0.6f;
				who = home[j];
			}
			if (j == 0 && d > n[S_RADIUS] + 16)
				scared = 1; /* left alone, they look for the heroes again */
		}
		d = root((home[0][0] - spot[0]) * (home[0][0] - spot[0]) + (home[0][2] - spot[2]) * (home[0][2] - spot[2]));
		if (d > n[S_RADIUS] + 9 && (spot[0] - eye.at[0]) * eye.f[0] + (spot[2] - eye.at[2]) * eye.f[2] < 0) { /* left behind, and nobody looks */
			for (j = first; j < end; j++)
				birds[s][j].mode = GONE;
			flock[s][i].there = 0;
			flock[s][i].t = 0.3f;
			continue;
		}
		scared |= close < 0 || (stands && flock[s][i].t < 0);
		for (j = first; j < end; j++) {
			Bird *b = &birds[s][j];
			if (scared && (b->mode == STANDS || (b->mode == COMES && close < 0)))
				takeOff(b, who, b->mode == COMES ? 0 : chance() * (close < 0 ? 0.3f : 1.2f));
			if (b->mode != GONE && dt > 0)
				birdOn(b, s, i, n, dt);
			birdSlot = (float)j + 0.98f * (b->lay > 1 ? 1 : b->lay);
			m += birdDrawn(c + m, b, n, shown);
		}
	}
	birdsCount("birds");
	return m;
}

/* The ground that the game walks on is coarser than the one that is seen. So
   the depth of the scene is asked, for each bird along a line that goes straight
   down through the place where it stands or is about to land: where does that
   line go behind what is seen? The graphics card keeps the answers and moves the
   corners by them, so nobody has to wait for it. */
static IDirect3DTexture9 *seenGround[SWARMS][2];
static IDirect3DPixelShader9 *groundLook;
static IDirect3DVertexShader9 *birdVs;
static int groundTurn[SWARMS], groundBroken;
static void noGroundLook(void)
{
	if (birdVs)
		IDirect3DVertexShader9_Release(birdVs);
	if (groundLook)
		IDirect3DPixelShader9_Release(groundLook);
	birdVs = NULL;
	groundLook = NULL;
	groundBroken = 0;
}
static void noGround(void)
{
	u32 i;
	for (i = 0; i < 2 * SWARMS; i++) {
		if (seenGround[i / 2][i % 2])
			IDirect3DTexture9_Release(seenGround[i / 2][i % 2]);
		seenGround[i / 2][i % 2] = NULL;
	}
}
static int birdGround(IDirect3DDevice9 *d, u32 s, float dt, const D3DSURFACE_DESC *b)
{
	static const char look[] = "sampler Old:register(s0);sampler D:register(s1);float4 S:register(c0);float4 V:register(c1);float4 K:register(c2);"
		"float4 main(float4 p:TEXCOORD0,float4 q:TEXCOORD1):COLOR{"
		"float2 o=tex2Dlod(Old,float4(q.x,0.5,0,0)).xy*q.y;float found=0,h=0,was=0,good=0;"
		"for(int i=0;i<52;i++){float y=V.z-i*0.034;float3 c=p.xyz+K.xyz*y;float w=max(c.z,0.01);"
		"float2 at=float2(0.5,0.5)+float2(c.x,-c.y)/w*0.5+S.xy*0.5;"
		"float e=w-V.y/min(tex2Dlod(D,float4(at,0,0)).r-V.x,-0.0000001);"
		"float now=step(0.05,c.z)*step(abs(at.x-0.5),0.5)*step(abs(at.y-0.5),0.5);"
		"float hit=step(0,e)*step(was,0)*now*good*step(e-was,0.12+w*0.07)*(1-found);" /* what jumps is the edge of something in front */
		"h+=hit*(y+0.034*e/max(e-was,0.0001));found+=hit;was=e;good=now;}"
		"float k=max(saturate(K.w*(abs(h-o.x)<0.1?V.w:min(1,2/V.w))),1-step(0.5,o.y));return float4(lerp(o.x,h,k*found),max(o.y,found),0,1);}";
	static const char move[] = "sampler L:register(s0);float4 K:register(c250);"
		"void main(float4 p:POSITION,float4 a:TEXCOORD0,float4 b:TEXCOORD1,out float4 o:POSITION,out float4 c:TEXCOORD0,out float4 e:TEXCOORD1){"
		"float s=floor(b.w),q=floor((s+0.5)/24),j=s-q*24;float2 f=tex2Dlod(L,float4((j+0.5)/48,0.5,0,0)).xy,g=tex2Dlod(L,float4((j+24.5)/48,0.5,0,0)).xy;"
		"float x=f.y>0.5||q<0.5?f.x:g.x,y=g.y>0.5?g.x:x;" /* where only one of them is seen, it counts for both */
		"float h=q<0.5?f.x:(x+y)*0.5+((q-1)/31.5-0.75)*clamp(y-x,-0.14,0.14);"
		"h*=frac(b.w)*1.0204;o=p+K*h;c=a;e=b;}";
	static Corner c[2 * BIRD_MOST * 6];
	static const BYTE order[6] = { 0, 1, 2, 2, 1, 3 };
	IDirect3DSurface9 *was = NULL, *ds = NULL, *to;
	ID3DBlob *code;
	DWORD *words;
	u32 i, j, k;
	float n[12], up[4];
	if (groundBroken || !depthTex)
		return 0;
	if (!birdVs) {
		if ((words = compile(move, sizeof move - 1, "main", "vs_3_0", "the birds on the ground", &code)) != NULL) {
			if (FAILED(IDirect3DDevice9_CreateVertexShader(d, words, &birdVs)))
				birdVs = NULL;
			code->lpVtbl->Release(code);
		}
		if (birdVs)
			groundLook = pixelShader(d, look, sizeof look - 1, "main", "the ground below the birds");
	}
	for (i = 0; i < 2 && birdVs && groundLook; i++)
		if (!seenGround[s][i]) {
			if (FAILED(IDirect3DDevice9_CreateTexture(d, 2 * BIRD_MOST, 1, 1, D3DUSAGE_RENDERTARGET, D3DFMT_A32B32G32R32F, D3DPOOL_DEFAULT, &seenGround[s][i], NULL))) {
				seenGround[s][i] = NULL;
				break;
			}
			for (j = 0; j < BIRD_MOST; j++)
				birds[s][j].asked = 0;
		}
	if (!birdVs || !groundLook || i < 2) {
		groundBroken = 1;
		say("birds: the ground that is seen cannot be told, so they stand on the one the game walks on");
		return 0;
	}
	for (j = 0; j < 2 * BIRD_MOST; j++) {
		Bird *f = &birds[s][j % BIRD_MOST];
		int two = swarm[s].n[S_BIRDS] >= 2.5f, back = j >= BIRD_MOST; /* below the front and below the back */
		int onIt = (f->mode == STANDS || f->mode == COMES) && (two || !back);
		const float *p = back ? f->from : f->mode == COMES ? f->to : f->at;
		float r[3], x0 = ((float)j * 2 - 1) / (2 * BIRD_MOST) - 1, x1 = ((float)j * 2 + 1) / (2 * BIRD_MOST) - 1;
		r[0] = p[0] - eye.at[0]; r[2] = p[2] - eye.at[2];
		r[1] = (f->mode == STANDS ? f->at[1] - 0.27f * swarm[s].n[S_SIZE] / 100 : f->to[1]) - eye.at[1];
		if (back)
			r[1] = f->from[1] - eye.at[1];
		else if (f->mode == STANDS && f->hop > 0) /* without the hop itself */
			r[1] = f->from[1] + (f->to[1] - f->from[1]) * (1 - f->hop) - eye.at[1];
		for (i = 0; i < 6; i++) {
			Corner *q = &c[6 * j + i];
			k = order[i];
			q->p[0] = k & 1 ? x1 : x0; q->p[1] = k & 2 ? -3.0f : 3.0f; q->p[2] = 0; q->p[3] = 1;
			q->a[0] = along(r, eye.r) / now.x; q->a[1] = along(r, eye.u) / now.y; q->a[2] = onIt ? along(r, eye.f) : -1000; q->a[3] = 0;
			q->b[0] = ((float)j + 0.5f) / (2 * BIRD_MOST); q->b[1] = f->asked ? 1.0f : 0.0f; q->b[2] = q->b[3] = 0;
		}
		if (back)
			f->asked = f->mode != GONE;
	}
	if (FAILED(IDirect3DDevice9_GetRenderTarget(d, 0, &was)) || !was)
		return 0;
	if (FAILED(IDirect3DDevice9_GetDepthStencilSurface(d, &ds)))
		ds = NULL;
	if ((to = surfaceOf(seenGround[s][groundTurn[s] ^ 1])) != NULL) {
		up[0] = eye.r[1] / now.x; up[1] = eye.u[1] / now.y; up[2] = now.a * eye.f[1]; up[3] = eye.f[1];
		n[0] = 1.0f / (float)b->Width; n[1] = 1.0f / (float)b->Height; n[2] = n[3] = 0;
		n[4] = now.a; n[5] = now.b;
		n[7] = swarm[s].n[S_BIRDS] >= 2.5f ? 4 : 1; /* who runs would be in the ground for a moment, if it were not known at once */
		n[6] = swarm[s].n[S_BIRDS] >= 2.5f ? 0.4f : 0.9f; /* from so high above: who runs goes below things too */
		n[8] = up[0]; n[9] = up[1]; n[10] = up[3]; n[11] = dt * (swarm[s].n[S_BIRDS] >= 2.5f ? 20 : 7); /* who runs is somewhere else soon */
		n[11] = n[11] > 1 ? 1 : n[11];
		IDirect3DDevice9_SetTexture(d, D3DVERTEXTEXTURESAMPLER0, NULL);
		IDirect3DDevice9_SetTexture(d, 0, NULL);
		IDirect3DDevice9_SetRenderTarget(d, 0, to);
		IDirect3DDevice9_SetDepthStencilSurface(d, NULL); /* it is read now */
		IDirect3DDevice9_SetRenderState(d, D3DRS_ZENABLE, 0);
		IDirect3DDevice9_SetRenderState(d, D3DRS_ALPHABLENDENABLE, 0);
		IDirect3DDevice9_SetSamplerState(d, 0, D3DSAMP_MINFILTER, D3DTEXF_POINT);
		IDirect3DDevice9_SetSamplerState(d, 0, D3DSAMP_MAGFILTER, D3DTEXF_POINT);
		IDirect3DDevice9_SetSamplerState(d, 1, D3DSAMP_MINFILTER, D3DTEXF_POINT);
		IDirect3DDevice9_SetSamplerState(d, 1, D3DSAMP_MAGFILTER, D3DTEXF_POINT);
		IDirect3DDevice9_SetTexture(d, 0, (IDirect3DBaseTexture9 *)seenGround[s][groundTurn[s]]);
		IDirect3DDevice9_SetTexture(d, 1, (IDirect3DBaseTexture9 *)depthTex);
		IDirect3DDevice9_SetPixelShaderConstantF(d, 0, n, 3);
		IDirect3DDevice9_SetPixelShader(d, groundLook);
		IDirect3DDevice9_SetVertexShader(d, swarmVs);
		IDirect3DDevice9_DrawPrimitiveUP(d, D3DPT_TRIANGLELIST, 2 * BIRD_MOST * 2, c, sizeof c[0]);
		groundTurn[s] ^= 1;
		IDirect3DDevice9_SetTexture(d, 1, NULL);
		IDirect3DDevice9_SetTexture(d, 0, NULL);
		IDirect3DDevice9_SetRenderTarget(d, 0, was);
		IDirect3DDevice9_SetDepthStencilSurface(d, ds);
		IDirect3DDevice9_SetRenderState(d, D3DRS_ZENABLE, 1);
		IDirect3DDevice9_SetRenderState(d, D3DRS_ALPHABLENDENABLE, 1);
		for (i = 0; i < 2; i++) {
			IDirect3DDevice9_SetSamplerState(d, i, D3DSAMP_MINFILTER, D3DTEXF_LINEAR);
			IDirect3DDevice9_SetSamplerState(d, i, D3DSAMP_MAGFILTER, D3DTEXF_LINEAR);
		}
		IDirect3DDevice9_SetTexture(d, D3DVERTEXTEXTURESAMPLER0, (IDirect3DBaseTexture9 *)seenGround[s][groundTurn[s]]);
		IDirect3DDevice9_SetVertexShaderConstantF(d, LEAF_C, up, 1);
		IDirect3DSurface9_Release(to);
	}
	IDirect3DSurface9_Release(was);
	if (ds)
		IDirect3DSurface9_Release(ds);
	if (to) {
		static int told;
		if (!told) {
			told = 1;
			say("birds: they stand on the ground that is seen");
		}
	}
	return to != NULL;
}

#include "beasts.h"

/* is an area one of those a shader names? Any if it names none; * stands for anything */
static int likeName(const char *p, const char *end, const char *s)
{
	for (; p < end; p++, s++) {
		if (*p == '*') {
			for (; ; s++) {
				if (likeName(p + 1, end, s))
					return 1;
				if (!*s)
					return 0;
			}
		}
		if (!*s || (*p | 32) != (*s | 32))
			return 0;
	}
	return !*s;
}
static char swarmZone[64];
static u32 zonesTold;
static int zoneIn(const char *list, const char *zone_)
{
	const char *p = list, *q;
	if (!*list)
		return 1;
	for (; *p; p = *q ? q + 1 : q) {
		for (q = p; *q && *q != ','; q++)
			;
		if (likeName(p, q, zone_))
			return 1;
	}
	return 0;
}

/* Akloria, the dark mirror world: its sky is not always in view, and the names of its houses begin with a D */
/* The game marks only houses as inside that one enters through a door. These are as
   well, and have a sky behind their windows. */
#define HALLS "transentine_research_center,ws_transentia_n_to_school"
/* Snow lies there, and no insect flies: the Aklorian Stronghold and the way to it,
   and Transentia. Elsewhere it is seen by the pictures on the ground, see snowNear. */
#define SNOWY "outpost,ws_*outpost*,transentia_city"
static int inAkloria(const char *zone_)
{
	return *zone_ && zoneIn("crystal_reef,cyantine_citadel,devil_belch,nassaria_grotto,outpost,shadow_world,ws_crystal_*,ws_devil_*,dcci_*,dcre_*", zone_);
}

/* after each picture: which places on plants are still near, and when to look for more */
static void perchLook(const float *hero, const char *zone_)
{
	static char was[64];
	static DWORD next;
	static u32 told;
	DWORD t = GetTickCount();
	u32 i, k;
	int want = 0;
	for (i = 0; i < swarmN; i++)
		want |= swarm[i].n[S_LAND] > 0 && swarm[i].shown > 0;
	if (lstrcmpA(zone_, was)) {
		lstrcpynA(was, zone_, sizeof was);
		perchN = perchNext = 0;
	}
	for (i = 0; i < perchN; i++) {
		const float *p = perch[i].at;
		if ((p[0] - hero[0]) * (p[0] - hero[0]) + (p[2] - hero[2]) * (p[2] - hero[2]) < 400)
			continue;
		perch[i] = perch[--perchN];
		perchNext = perchN;
		i--;
	}
	if (want && (int)(t - next) >= 0) {
		next = t + 300;
		perchFrame = frames + 1;
	}
	for (i = k = 0; i < perchN; i++)
		k += (perch[i].at[0] - hero[0]) * (perch[i].at[0] - hero[0]) + (perch[i].at[2] - hero[2]) * (perch[i].at[2] - hero[2]) < 36;
	if (want && k > 5 && told < 3 && (told == 0 || frames % 3600 == 0)) {
		told++;
		say("swarm: %u places on plants are known, %u of them near", perchN, k);
	}
}

/* puts the triangles of the shadows behind all others, and tells where they begin */
static u32 shadesLast(Corner *c, u32 m)
{
	static Corner shades[BIRD_MOST * 96];
	u32 i, k, n = 0, all = 0;
	for (i = k = 0; i + 2 < m; i += 3) {
		if (c[i].a[2] == 4 && all + 3 <= sizeof shades / sizeof shades[0]) {
			memcpy(shades + all, c + i, 3 * sizeof c[0]);
			all += 3;
			continue;
		}
		for (n = 0; n < 3; n++, k++)
			if (k != i + n)
				c[k] = c[i + n];
	}
	n = k;
	memcpy(c + n, shades, all * sizeof c[0]);
	return n;
}

/* Which sky is over this place: 0 none, 1 a bright one, 2 a dark one. Who looks down
   at the ground sees none, and it is still there: so it is remembered for the area,
   until somebody has gone far from where it was seen last, as into a cave. */
static int skyNow(const char *zone_, const float *hero, float dt)
{
	static struct { char zone[64]; float at[3], t; int is; } was;
	int dark, bright;
	if (lstrcmpiA(was.zone, zone_)) { /* that of the area before does not count */
		lstrcpynA(was.zone, zone_, sizeof was.zone);
		was.is = 0;
		darkSky = brightSky = 0;
	}
	dark = darkSky && frames - darkSky < 30;
	bright = !dark && brightSky && frames - brightSky < 30;
	if (dark || bright) {
		memcpy(was.at, hero, 12);
		was.t = 0;
		return was.is = dark ? 2 : 1;
	}
	was.t += dt;
	if (was.is && (!*zone_ || (was.t > 8 && (hero[0] - was.at[0]) * (hero[0] - was.at[0]) + (hero[2] - was.at[2]) * (hero[2] - was.at[2]) > 25 * 25)))
		was.is = 0;
	return was.is;
}

static void swarmDraw(IDirect3DDevice9 *d)
{
	static Corner c[BIRD_MOST * BEAST_CORNERS + 256]; /* they need the most */
	static LONGLONG last;
	static float clock;
	IDirect3DSurface9 *back = NULL, *to = NULL;
	D3DSURFACE_DESC b;
	LONGLONG t = ticks();
	float dt = last ? (float)((double)(t - last) * pace.each / 1000) : 0, home[4][3], k[8] = { 0 };
	u32 i, j, n, h, h2, m, kept = 0;
	DWORD deepTest = D3DCMP_LESSEQUAL, bias = 0, slope = 0;
	D3DVIEWPORT9 all = { 0, 0, 0, 0, 0, 1 };
	int inside, roofed, snowy;
	int dark, bright, akloria;
	char z[64];
	last = t;
	dt = dt > 0.1f ? 0.1f : dt < 0 ? 0 : dt;
	lookEye();
	if (!swarmVs || !eye.ok || !eye.side || !now.votes || !(now.x > 0) || (h = heroes(home)) == 0)
		return;
	if (menuOpen(0))
		dt = 0;
	clock += dt;
	if (clock > 3600)
		clock -= 3600;
	zoneAt(12, z);
	akloria = inAkloria(z);
	bright = skyNow(z, home[0], dt);
	dark = bright == 2;
	bright = bright == 1;
	pondArea(z);
	if (pondWanted > 0) {
		pondWanted--;
		pondTurn(home[0], dt);
	}
	perchLook(home[0], z);
	for (i = 0; i < swarmN; i++)
		if (swarm[i].n[S_INDOORS] < 0.5f || (swarm[i].n[S_BIRDS] < 1.5f && swarm[i].shown > 0))
			solid.wanted = 3;
	if (solid.wanted && !clearWay && !solid.looked) { /* the walls that the game knows */
		solid.looked = 1;
		findWay();
	}
	solidTurn(z, home, h, dt);
	inside = insideNow() || zoneIn(HALLS, z); /* the sky can be seen there through a window */
	snowy = zoneIn(SNOWY, z) || snowNear(home[0]);
	roofed = lid.inside || (!lid.asked && solid.waited < 4 * PHASES);
	if (*z && lstrcmpiA(z, swarmZone)) { /* for whoever wonders where they are */
		lstrcpynA(swarmZone, z, sizeof swarmZone);
		for (i = 0; i < swarmN; i++)
			if (*swarm[i].zones && zonesTold < 20) {
				zonesTold++;
				say("swarm: %s %s in %s", swarm[i].title, zoneIn(swarm[i].zones, z) ? "can be" : "is not", z);
			}
	}
	for (i = 0; i < swarmN; i++) {
		const float *s = swarm[i].n;
		int here = (s[S_INDOORS] >= 0.5f || (!inside && (dark || bright || (akloria && (s[S_BIRDS] < 0.5f || lstrcmpiA(z, "nassaria_grotto")))))) && (s[S_WORLD] < 0.5f || (dark || akloria) == (s[S_WORLD] >= 1.5f)) && zoneIn(swarm[i].zones, z);
		float *shown = &swarm[i].shown;
		if (roofed && s[S_INDOORS] < 0.5f && (s[S_BIRDS] < 1.5f || s[S_BIRDS] >= 2.5f) && !(akloria && s[S_BIRDS] < 0.5f)) /* fish stay in their pond, and Akloria's moths are everywhere there */
			here = 0;
		if (s[S_BIRDS] < 0.5f && !*swarm[i].zones && (snowy || (s[S_INDOORS] < 0.5f && !lid.asked && solid.waited < 4 * PHASES))) /* but not in the snow, unless a shader names its areas */
			here = 0;
		if (*shown <= 0 && here)
			for (j = 0; j < SWARM_MOST; j++) {
				flies[i][j].at[1] = 1e9f;
				if (j < BIRD_MOST)
					birds[i][j].mode = GONE, beasts[i][j].mode = GONE;
				if (j < FLOCKS) {
					flock[i][j].there = 0;
					flock[i][j].t = j < 2 ? 0 : 1 + 6 * chance();
					flock[i][j].fresh = j < 2;
				}
			}
		*shown += here ? dt * 0.7f : -dt * 0.7f;
		*shown = *shown < 0 || (inside && !here) ? 0 : *shown > 1 ? 1 : *shown;
		if (*shown <= 0)
			continue;
		n = s[S_COUNT] > SWARM_MOST ? SWARM_MOST : (u32)s[S_COUNT];
		m = s[S_BIRDS] >= 1.5f ? beastsDrawn(c, i, home, h, dt, *shown) : s[S_BIRDS] >= 0.5f ? birdsDrawn(c, i, home, h, dt, *shown) : 0;
		for (j = 0; j < n && s[S_BIRDS] < 0.5f; j++) {
			Fly *f = &flies[i][j];
			flySlot = 0;
			flyOn(f, s, home[j % h], dt, j, swarm[i].kinds, j < BIRD_MOST);
			if (s[S_LAND] > 0 && !j)
				pondWanted = 3; /* they do not sit down below water */
			if (s[S_LAND] > 0 && j < BIRD_MOST) { /* the ground that is seen is asked for as with the birds */
				Bird *q = &birds[i][j];
				q->mode = f->plant || f->mode == FLIES ? GONE : f->mode == SITS ? STANDS : COMES;
				memcpy(q->to, f->spot, 12);
				memcpy(q->at, f->spot, 12);
				q->at[1] += 0.27f * s[S_SIZE] / 100;
				q->hop = 0;
				flySlot = (float)j + 0.98f * f->lay;
			}
			m += flyDrawn(c + m, &flies[i][j], s, *shown, !swarm[i].kinds, swarm[i].whole);
		}
		if (!m)
			continue;
		if (!swarm[i].told) {
			swarm[i].told = 1;
			say("swarm: %s, around %u heroes in %s", swarm[i].title, h, z);
		}
		if (!kept) {
			if (FAILED(IDirect3DDevice9_GetBackBuffer(d, 0, 0, D3DBACKBUFFER_TYPE_MONO, &back)))
				return;
			IDirect3DSurface9_GetDesc(back, &b);
			if (!targets(d, &b) || (to = surfaceOf(copy)) == NULL || FAILED(IDirect3DDevice9_StretchRect(d, back, NULL, to, NULL, D3DTEXF_NONE)) ||
			    (!now.inScene && FAILED(IDirect3DDevice9_BeginScene(d))))
				break;
			kept = 1;
			keep(d);
			IDirect3DDevice9_GetRenderState(d, D3DRS_ZFUNC, &deepTest);
			IDirect3DDevice9_GetRenderState(d, D3DRS_DEPTHBIAS, &bias);
			IDirect3DDevice9_GetRenderState(d, D3DRS_SLOPESCALEDEPTHBIAS, &slope);
			IDirect3DDevice9_SetRenderState(d, D3DRS_DEPTHBIAS, 0);
			IDirect3DDevice9_SetRenderState(d, D3DRS_SLOPESCALEDEPTHBIAS, 0);
			/* The game is about to draw its display, and has squeezed the depth for
			   it, so that all of that is in front of the scene. */
			all.Width = b.Width;
			all.Height = b.Height;
			IDirect3DDevice9_SetViewport(d, &all);
			for (j = 0; j < PLAIN; j++)
				IDirect3DDevice9_SetRenderState(d, plain[j][0], plain[j][1]);
			IDirect3DDevice9_SetRenderState(d, D3DRS_ZENABLE, 1);
			IDirect3DDevice9_SetRenderState(d, D3DRS_ZWRITEENABLE, 1);
			IDirect3DDevice9_SetRenderState(d, D3DRS_ZFUNC, D3DCMP_LESSEQUAL);
			IDirect3DDevice9_SetRenderState(d, D3DRS_ALPHABLENDENABLE, 1);
			for (j = 0; j < SAMPLER; j++)
				IDirect3DDevice9_SetSamplerState(d, 0, samplerStates[j], j < 2 ? D3DTADDRESS_CLAMP : j < 4 ? D3DTEXF_LINEAR : 0);
			IDirect3DDevice9_SetFVF(d, D3DFVF_XYZW | D3DFVF_TEX2 | D3DFVF_TEXCOORDSIZE4(0) | D3DFVF_TEXCOORDSIZE4(1));
			IDirect3DDevice9_SetVertexShader(d, swarmVs);
			IDirect3DDevice9_SetTexture(d, 0, (IDirect3DBaseTexture9 *)copy);
			k[0] = clock; k[1] = (float)b.Width; k[2] = (float)b.Height;
			for (j = 0; j < SAMPLER; j++)
				IDirect3DDevice9_SetSamplerState(d, 1, samplerStates[j], j < 2 ? D3DTADDRESS_CLAMP : j < 5 ? D3DTEXF_LINEAR : 0);
		}
		if ((s[S_BIRDS] >= 0.5f && (int)(s[S_BIRDS] + 0.5f) != FISH) || s[S_LAND] > 0) {
			int onGround = birdGround(d, i, dt, &b);
			IDirect3DDevice9_SetViewport(d, &all);
			IDirect3DDevice9_SetTexture(d, 0, (IDirect3DBaseTexture9 *)copy);
			IDirect3DDevice9_SetVertexShader(d, onGround ? birdVs : swarmVs);
		} else
			IDirect3DDevice9_SetVertexShader(d, swarmVs);
		k[3] = swarm[i].whole ? -(float)swarm[i].kinds : (float)swarm[i].kinds;
		k[4] = (int)(s[S_BIRDS] + 0.5f) == FISH && deep && deepIn == frames + 1;
		IDirect3DDevice9_SetPixelShaderConstantF(d, 0, k, 2);
		IDirect3DDevice9_SetTexture(d, 1, (IDirect3DBaseTexture9 *)swarm[i].wings);
		if (k[4] > 0) {
			for (j = 0; j < SAMPLER; j++)
				IDirect3DDevice9_SetSamplerState(d, 2, samplerStates[j], j < 2 ? D3DTADDRESS_CLAMP : j < 4 ? D3DTEXF_POINT : 0);
			IDirect3DDevice9_SetTexture(d, 2, (IDirect3DBaseTexture9 *)deep);
		}
		IDirect3DDevice9_SetPixelShader(d, swarm[i].paint);
		/* First who it is, then their shadows, which must not hide what stands in
		   them. Shadows and insects are no part of the depth: the shaders for
		   shade would make a dark box around each piece of a wing. */
		h2 = s[S_BIRDS] >= 0.5f ? shadesLast(c, m) : 0;
		IDirect3DDevice9_SetRenderState(d, D3DRS_ZWRITEENABLE, h2 > 0);
		if (h2)
			IDirect3DDevice9_DrawPrimitiveUP(d, D3DPT_TRIANGLELIST, h2 / 3, c, sizeof c[0]);
		if (h2 < m) {
			IDirect3DDevice9_SetRenderState(d, D3DRS_ZWRITEENABLE, 0);
			IDirect3DDevice9_DrawPrimitiveUP(d, D3DPT_TRIANGLELIST, (m - h2) / 3, c + h2, sizeof c[0]);
		}
	}
	if (kept) {
		IDirect3DDevice9_SetTexture(d, D3DVERTEXTEXTURESAMPLER0, NULL);
		IDirect3DDevice9_SetTexture(d, 0, NULL);
		IDirect3DDevice9_SetTexture(d, 1, NULL);
		IDirect3DDevice9_SetRenderState(d, D3DRS_ZFUNC, deepTest);
		IDirect3DDevice9_SetRenderState(d, D3DRS_DEPTHBIAS, bias);
		IDirect3DDevice9_SetRenderState(d, D3DRS_SLOPESCALEDEPTHBIAS, slope);
		putBack(d);
		if (!now.inScene)
			IDirect3DDevice9_EndScene(d);
	}
	if (to)
		IDirect3DSurface9_Release(to);
	if (back)
		IDirect3DSurface9_Release(back);
}

#include "steps.h"

#define SCENE 20 /* with fewer 3D draws it is a menu or a loading screen */

static void sceneDone(IDirect3DDevice9 *d, int late) /* late: all of the picture is drawn, with the display */
{
	now.done = 1;
	if (printPaint && !late && now.deep >= SCENE && !off)
		stepsDraw(d);
	if (swarmN && !late && now.deep >= SCENE && !off)
		swarmDraw(d);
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
	if (!late && now.deep >= SCENE && trailOn())
		trailDraw(d);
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
			sceneDone(d, 0);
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
		sceneDone(d, 0);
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
static int waterSceneNow(IDirect3DDevice9 *d, int all) /* all: not only the depth */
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
	if (!to || !out || (all && FAILED(IDirect3DDevice9_StretchRect(d, back, NULL, to, NULL, D3DTEXF_NONE))))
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
	deepIn = frames + 1;
	ok = 1;
	if (!all)
		goto back;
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
	waterFresh = 1;
back:
	IDirect3DDevice9_SetRenderTarget(d, 0, back);
	IDirect3DDevice9_SetDepthStencilSurface(d, ds);
	putBack(d);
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
	int ok = waterSceneNow(d, 1);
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

/* Fish are drawn when all else is, and what is in the water then lies behind its
   surface. So the depth is kept before the first water of a picture is drawn.
   With a shader for water that is done anyway. */
static void fishBehind(IDirect3DDevice9 *d)
{
	u32 i;
	if (deepIn == frames + 1 || !setPs || !flatten || !depthTex || off || broken || waterBroken || !now.onBack || now.flat || now.rhw || !(now.b < 0))
		return;
	for (i = 0; i < 8 && waterOld[i] != setPs; i++)
		;
	if (i < 8 && !(water && waterFresh))
		waterSceneNow(d, 0);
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

/* the steps of a climb that began in first person, see climbing() in runtime/walk */
static void climbLook(void)
{
	static u32 at, said;
	static int looked;
	static BYTE told;
	struct { BYTE wait, still, step, steps; float since; u32 what; int waited; BYTE was[32]; } v;
	char b[256];
	int n = 0;
	if (!looked) {
		looked = 1;
		at = section(0x7865682e, 0x6d61); /* .hexam */
		if (at && !peek((void *)at, &at, 4))
			at = 0;
	}
	if (!at || said > 200 || !peek((void *)(at + 444), &v, sizeof v) || v.steps == told)
		return;
	if ((BYTE)(v.steps - told) > 32)
		told = v.steps - 32;
	for (; told != v.steps; told++) {
		BYTE k = v.was[told & 31];
		if (n < 180 && (k & 192 || n))
			n += wsprintfA(b + n, k & 128 ? " %u(helped, %x)" : " %u", k & 15, v.what);
	}
	if (n)
		said++, say("first person: climbing, steps%s", b);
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
		sceneDone(d, 1);
	trailLook(d);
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
		climbLook();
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

/* Is the level a house or another place inside? The game marks those itself, see
   what it offers as IsInInterior. */
static int insideNow(void)
{
	void *(__cdecl *world)(void) = inGame("?GetWorld@@YAPAVCWorld@@XZ");
	void *w = world ? world() : NULL;
	u32 marks = 0;
	return w && peek((char *)w + 12, &w, 4) && w && peek((char *)w + 80, &marks, 4) && marks & 2;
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

#define LAYER "69" /* one more with each change of this program */
#include "panel.h"

static int debugSpeed, debugPaused, debugCamera, debugWire;

/* F6: the first time without the debug keys it says so, the second time they are on */
static void panelKey(void)
{
	static int f6;
	char x[24], y[24], z[24];
	float p[3];
	if (!pressed(VK_F6, &f6))
		return;
	if (!debugOn) {
		if (!panelN) {
			panelLine("The debug keys are off");
			panelLine("Press F6 again to turn them on until the game is closed.");
			panelLine("To have them always: Hexam Editor, Launcher page,");
			panelLine("\"Crash log and debug keys\".");
			panelUntil = GetTickCount() + 10000;
			return;
		}
		debugOn = 1;
		say("debug: turned on with F6");
	}
	panelUntil = 0;
	panelOpen = !panelOpen;
	if (!panelOpen)
		return;
	if (zone[0] && placeNow(p))
		say("debug: %s at %s %s %s", zone, number(x, p[0]), number(y, p[1]), number(z, p[2]));
	else
		say("debug: not in a level");
}

static void panelShow(IDirect3DDevice9 *d, DWORD tick)
{
	static const char *const names[] = { "normal", "slow", "fast" };
	static DWORD since;
	static u32 from, rate;
	char x[24];
	float p[3];
	if (tick - since >= 500) {
		rate = tick - since < 5000 ? (frames - from) * 1000 / (tick - since) : 0;
		since = tick;
		from = frames;
	}
	if (panelOpen) {
		panelN = 0;
		panelLine("Debug menu, layer " LAYER);
		panelLine("Level\t%s", zone[0] ? zone : "none, the keys wait for one");
		if (zone[0] && placeNow(p)) {
			panelLine("X\t%s", number(x, p[0]));
			panelLine("Height\t%s", number(x, p[1]));
			panelLine("Z\t%s", number(x, p[2]));
		}
		panelLine("FPS\t%u", rate);
		panelLine("");
		panelLine("F5\tFree camera: %s", debugCamera ? "on (second controller)" : "off");
		panelLine("F6\tClose this menu");
		panelLine("F7\tSpeed: %s", names[debugSpeed]);
		panelLine("F8\tPause: %s", debugPaused ? "on" : "off");
		panelLine("F11\tWireframe: %s", debugWire ? "on" : "off");
	} else if (!panelUntil || (int)(tick - panelUntil) >= 0)
		panelN = 0;
	if (panelN)
		panelDraw(d);
}

static void debugKeys(void)
{
	static int f5, f7, f8, f11;
	static const float paces[] = { 1, 0.25f, 3 };
	static const char *const names[] = { "normal", "slow", "fast" };
	int inLevel = zone[0] != 0;
	if (pressed(VK_F5, &f5) && inLevel) {
		void *(__cdecl *pad)(void) = inGame("?GetDebugPad@@YAPAVCDebugPad@@XZ");
		void(__attribute__((thiscall)) *fly)(void *) = inGame("?DebugPad_ToggleFlyCamera@CDebugPad@@QAEXXZ");
		void *d = pad ? pad() : NULL;
		if (d && fly) {
			say("debug: free camera");
			fly(d);
			debugCamera = !debugCamera;
		}
	}
	if (pressed(VK_F7, &f7)) {
		void(__cdecl *speed)(float) = inGame("?SetMasterGameSpeed@@YAXM@Z");
		if (speed) {
			debugSpeed = (debugSpeed + 1) % 3;
			speed(paces[debugSpeed]);
			say("debug: speed %s", names[debugSpeed]);
		}
	}
	if (pressed(VK_F8, &f8) && inLevel) {
		void(__cdecl *f)(void) = inGame(debugPaused ? "?UnpauseGame@@YAXXZ" : "?PauseGame@@YAXXZ");
		if (f) {
			f();
			debugPaused = !debugPaused;
			say("debug: %s", debugPaused ? "paused" : "goes on");
		}
	}
	if (pressed(VK_F11, &f11)) {
		void(__cdecl *f)(void) = inGame("?ToggleWireframe@@YAXXZ");
		if (f) {
			f();
			debugWire = !debugWire;
			say("debug: wireframe");
		}
	}
}

/* --------------------------------------------- the display in the game */
/* Life, map and quick slots: another size, or out of sight. They are flat and
   come after the scene. The game says whether they are what it shows now, and
   not a menu or a talk. Every corner of the picture is a place of its own, that
   grows or shrinks towards the corner; what is between stays. */
typedef struct { float x0, y0, x1, y1; } Box;
static float hudSize = 1;
static int hudKey, hudGone, hudNow, hudDown, quickOpen;
static int hudPass; /* the picture goes dark or comes back, or the game loads the next place */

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
static int menuOpen(int pass)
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
	return !pass && speed && (p = speed()) != NULL && peek(p + 0x28, &stopped, 1) && stopped;
}

/* Two things the game keeps to itself: whether it turns the disc of its loading
   sign, and whether a loading picture is up. The functions that put an end to
   them begin with setting them, which says where they are. */
static int flagSet(const char *end, u32 at, u32 code, u32 mask, u32 len)
{
	const char *f = inGame(end);
	unsigned char set = 0;
	u32 c = 0, where = 0;
	return f && peek(f + at, &c, 4) && (c & mask) == code && peek(f + at + len, &where, 4) && peek((void *)(UINT_PTR)where, &set, 1) && set;
}
static int loadSign(void) { return flagSet("?ClearLoadingIcon@@YAXXZ", 10, 0xa2, 0xff, 1); }
static int loadPicture(void) { return flagSet("?RemoveLoadingScreen@@YAXXZ", 1, 0x05c6, 0xffff, 2); }

static void hudLook(DWORD tick)
{
	static DWORD look;
	void *(__cdecl *scene)(void), *(__cdecl *fader)(void);
	unsigned char (__cdecl *quick)(void);
	char *p;
	float dark = 0;
	static int whyNot;
	static u32 since;
	int state = 0, pass, was = hudPass, k;
	if (frames == 1 || (int)(tick - look) >= 0) {
		look = tick + 1000;
		hudRead();
	}
	hudNow = hudPass = 0;
	if (!hudOn)
		return;
	if (hudKey && pressed(hudKey, &hudDown)) {
		hudGone = !hudGone;
		say("display: %s", hudGone ? "hidden" : "shown");
	}
	scene = inGame("?GetUIScene@@YAPAVCUIScene@@XZ");
	fader = inGame("?GetScreenFader@@YAPAVCScreenFader@@XZ");
	pass = (fader && (p = fader()) != NULL && peek(p + 0x78, &dark, 4) && dark > 0.001f) | loadSign() << 1;
	if (!scene || !(p = scene()) || !peek(p + 0x174, &p, 4) || !p || !peek(p + 0xb8, &state, 4))
		return;
	if (pass && !was) {
		static int told;
		if (told++ < 3)
			say("display: on the way to another place (%d, %d, %d)", pass, state, loadPicture());
	}
	hudPass = pass;
	k = state != 1 ? 1 : menuOpen(pass) ? 2 : pass && loadPicture() ? 3 : 0;
	if (k != whyNot) {
		static const char *const why[] = { "", "a menu or a talk", "the game stands still", "a loading picture" };
		static int told;
		if (!k && frames - since < 120 && told < 20) {
			told++;
			say("display: %u pictures at its own size, for %s", frames - since, why[whyNot]);
		}
		since = frames;
		whyNot = k;
	}
	if (k)
		return;
	quick = inGame("?QuickMenuIsActive@@YA_NXZ");
	quickOpen = quick && quick();
	if (quickOpen && !hudGone && hudSize > 1)
		return;
	hudNow = 1;
}

/* The quick menu lies over the corners at the left and the middle, so it has to
   stay in one piece: its list, and what is said below about the chosen thing.
   The game puts it at the same part of every picture. It shrinks towards the
   middle of the left side. There is no room for a larger one beside the heroes,
   so while it is open a large display has its own size. */
static const Box quickAt[2] = { { 0, 0.09f, 0.506f, 0.726f }, { 0, 0.726f, 0.683f, 0.93f } };

/* Some things lie across the borders between the corners and the middle, or in
   the middle of the picture: a tutorial, what a sign says, the name of an area, the bar of a
   strong enemy. They are looked for, and each of them is one piece, that grows
   or shrinks towards the edge it is near to. */
#define PANELS 6
static Box boxes[512], rawBox[512], panels[PANELS]; /* the second: as the game gives them, in its own numbers */
static struct { float s, x, y; int over; } panelAt[PANELS]; /* its size, around which place, and does it lie across a border */
static Box panelsWere[16];
static u32 panelsTold, boxesN, panelsN, boxesFrom; /* those of what is drawn now begin there */
static const float cornerTop = 0.44f, cornerLow = 0.54f;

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

/* Does it belong to what is always in a corner: the map, the quick slots, the
   combo, the heroes? They reach over the borders with what cannot be seen of them. */
static int ofCorner(const Box *b, float f)
{
	static const float at[4][4] = { { 0.31f, 0.42f, 0.19f, 0.23f }, { 0.2f, 0.42f, 0.12f, 0.2f }, { 0.33f, 0.22f, 0.16f, 0.11f }, { 0.36f, 0.46f, 0.1f, 0.13f } }; /* from the corner: how far it reaches, and something that is always part of it */
	float x = (b->x0 + b->x1) / 2, y = (b->y0 + b->y1) / 2, px, py;
	int i;
	for (i = 0; i < 4; i++) {
		if ((i & 1 ? 1 - x : x) < at[i][0] * f && (i & 2 ? 1 - y : y) < at[i][1])
			return 1;
		px = i & 1 ? 1 - at[i][2] * f : at[i][2] * f;
		py = i & 2 ? 1 - at[i][3] : at[i][3];
		if (b->x0 < px && b->x1 > px && b->y0 < py && b->y1 > py)
			return 1;
	}
	return 0;
}
/* Does it lie across a border? */
static int across4(const Box *b, float l, float h)
{
	if ((b->y0 < cornerTop || b->y1 > cornerLow) && ((b->x0 < l && b->x1 > l) || (b->x0 < h && b->x1 > h)))
		return 1;
	return (b->x0 < l || b->x1 > h) && ((b->y0 < cornerTop && b->y1 > cornerTop) || (b->y0 < cornerLow && b->y1 > cornerLow));
}

/* The map is made of pictures, one for each part of the level, that reach far
   beyond its ring; a mask leaves only what is inside. They are no panels. The
   game keeps a list of them, with their places on a screen of 640 by 480. */
static u32 mapParts(Box *to, Box *raw, u32 most, float f)
{
	const unsigned char *look = inGame("?UIMapManagerRefreshVisibleSectors@@YAXXZ");
	u32 list[128], at = 0, n = 0, i, k, all = 0;
	unsigned char op = 0;
	struct { u32 n, room, first; } v;
	if (!look || !peek(look, &op, 1) || op != 0xa1 || !peek(look + 1, &at, 4) || !peek((void *)(UINT_PTR)at, &at, 4) || !at || !peek((void *)(UINT_PTR)(at + 0x30), &v, 12) || !v.first)
		return 0;
	n = v.n < 128 ? v.n : 128;
	if (!n || !peek((void *)(UINT_PTR)v.first, list, n * 4))
		return 0;
	for (i = 0; i < n && all < most; i++) {
		float c[12];
		Box b = { 1e6f, 1e6f, -1e6f, -1e6f };
		u32 p = 0;
		if (!list[i] || !peek((void *)(UINT_PTR)(list[i] + 8), &p, 4) || !p || !peek((void *)(UINT_PTR)(p + 0x44), c, sizeof c))
			continue;
		for (k = 0; k < 4; k++) {
			float x = c[3 * k], y = c[3 * k + 1];
			b.x0 = x < b.x0 ? x : b.x0; b.x1 = x > b.x1 ? x : b.x1;
			b.y0 = y < b.y0 ? y : b.y0; b.y1 = y > b.y1 ? y : b.y1;
		}
		if (!(b.x1 > b.x0 && b.y1 > b.y0))
			continue;
		raw[all] = b;
		to[all].x0 = b.x0 / 640 * f; to[all].x1 = b.x1 / 640 * f;
		to[all].y0 = 1 - b.y1 / 480; to[all++].y1 = 1 - b.y0 / 480; /* up is more there */
	}
	return all;
}
static int sameBox(const Box *a, const Box *b, float by)
{
	const float *p = &a->x0, *q = &b->x0;
	int i;
	for (i = 0; i < 4; i++)
		if (!(p[i] - q[i] < by && q[i] - p[i] < by))
			return 0;
	return 1;
}
/* takes them out of what was drawn, when there is something that could be one */
static void leaveMap(float f)
{
	static Box parts_[128], raws[128];
	static int told;
	u32 i, k, n = 0, to = 0, asked = 0;
	for (i = 0; i < boxesN; i++) {
		const Box *b = boxes + i;
		if (b->y1 - b->y0 >= 0.02f && b->x1 - b->x0 >= 0.03f && !ofCorner(b, f)) {
			if (!asked) {
				asked = 1;
				n = mapParts(parts_, raws, 128, f);
				if (!n)
					return;
			}
			for (k = 0; k < n && !sameBox(b, parts_ + k, 0.012f) && !sameBox(rawBox + i, raws + k, 1); k++)
				;
			if (k < n) {
				if (!told) {
					told = 1;
					say("display: the map has %u parts, they stay together", n);
				}
				continue;
			}
		}
		boxes[to++] = *b;
	}
	boxesN = to;
}

static void findPanels(void)
{
	float l, h, f = screenW ? 1.7778f * (float)screenH / (float)screenW : 1;
	u32 i, k, again;
	panelsN = 0;
	f = f > 1.3334f ? 1.3334f : f;
	if (screenW && screenH) {
		bands(&l, &h);
		leaveMap(f);
		for (i = 0; i < boxesN && panelsN < PANELS; i++) {
			Box b = boxes[i];
			float w, t = b.y1 - b.y0, off_;
			if (t < 0.02f || b.x1 - b.x0 > 0.9f || (b.x1 - b.x0) * t > 0.4f || ofCorner(&b, f))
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
			if (w < 0.1f * f || w > 0.9f || w * t > 0.4f || ofCorner(&b, f))
				continue;
			if (!across4(&b, l, h) && (w < 0.15f || off_ > 0.012f || off_ < -0.012f)) /* what is only in the middle has to be right in the middle of it: over a monster there are things too */
				continue;
			if (quickOpen && b.y0 > 0.25f && (off_ > 0.012f || off_ < -0.012f)) /* that is the quick menu */
				continue;
			for (k = 0; k < panelsN; k++) {
				float left = panels[k].x0 - b.x0, right = panels[k].x1 - b.x1;
				if (touch(panels + k, &b, 0.004f) || (left < 0.01f && left > -0.01f && right < 0.01f && right > -0.01f && touch(panels + k, &b, 0.03f)))
					break; /* the same, or lines of a list */
			}
			if (k < panelsN)
				join(panels + k, &b);
			else
				panels[panelsN++] = b;
		}
		/* its ends are narrow pieces of their own, right at its sides and not higher */
		for (again = 0; again < 3 && panelsN; again++)
			for (k = 0; k < panelsN; k++) {
				Box *p = panels + k, q = *p;
				float mid;
				for (i = 0; i < boxesN; i++) {
					const Box *b = boxes + i;
					float left = b->x1 - p->x0, right = b->x0 - p->x1;
					if (b->x1 - b->x0 < 0.06f && b->y0 >= p->y0 - 0.006f && b->y1 <= p->y1 + 0.006f && ((left < 0.004f && left > -0.004f) || (right < 0.004f && right > -0.004f)))
						join(&q, b);
				}
				mid = q.x0 + q.x1 - p->x0 - p->x1;
				if (mid < 0.02f && mid > -0.02f) /* both ends or none */
					*p = q;
				/* and a picture may stick out of it a little */
				q = *p;
				for (i = 0; i < boxesN; i++) {
					const Box *b = boxes + i;
					float x = (b->x1 < p->x1 ? b->x1 : p->x1) - (b->x0 > p->x0 ? b->x0 : p->x0), y = (b->y1 < p->y1 ? b->y1 : p->y1) - (b->y0 > p->y0 ? b->y0 : p->y0), all = (b->x1 - b->x0) * (b->y1 - b->y0);
					if (x > 0 && y > 0 && x * y > 0.5f * all && all < 0.4f * (p->x1 - p->x0) * (p->y1 - p->y0))
						join(&q, b);
				}
				*p = q;
			}
		for (k = 0; k < panelsN; k++) {
			const Box *p = panels + k;
			float x = (p->x0 + p->x1) / 2, y = (p->y0 + p->y1) / 2, s = hudSize, most, side;
			panelAt[k].over = across4(p, l, h);
			panelAt[k].x = x < 0.4f ? 0 : x > 0.6f ? 1 : 0.5f;
			panelAt[k].y = y < 0.36f ? 0 : y > 0.64f ? 1 : 0.5f;
			if (s > 1 && panelAt[k].x == 0.5f) { /* it is not to grow into the corners, nor over the edge */
				int up = p->y0 < cornerTop, low = p->y1 > cornerLow;
				side = 0.5f - (up || low ? 0.28f * f * s : 0.02f);
				most = p->x0 < 0.499f ? side / (0.5f - p->x0) : s;
				s = most < s ? most : s;
				side = 0.5f - (low ? 0.32f * f * hudSize : up ? 0.18f * f * hudSize : 0.02f);
				most = p->x1 > 0.501f ? side / (p->x1 - 0.5f) : s;
				s = most < s ? most : s;
				s = s < 1 ? 1 : s;
			}
			panelAt[k].s = s;
			if (panelsTold < 16) { /* for the log: which ones there have been */
				for (i = 0; i < panelsTold && !touch(panelsWere + i, p, -0.02f); i++)
					;
				if (i == panelsTold) {
					panelsWere[panelsTold++] = *p;
					say("display: one piece from %d,%d to %d,%d of 1000, size %d%%", (int)(p->x0 * 1000), (int)(p->y0 * 1000), (int)(p->x1 * 1000), (int)(p->y1 * 1000), (int)(s * 100 + 0.5f));
				}
			}
		}
	}
	boxesN = boxesFrom = 0;
}

/* The bar over a monster stays there, wherever that is. Those of the things that
   are drawn right now. */
static u32 findBars(Box *to, u32 most)
{
	float l, h, f = 1.7778f * (float)screenH / (float)screenW;
	u32 i, k, n = 0;
	bands(&l, &h);
	f = f > 1.3334f ? 1.3334f : f;
	for (i = boxesFrom; i < boxesN; i++) {
		const Box *b = boxes + i;
		float w = b->x1 - b->x0, t = b->y1 - b->y0, x = (b->x0 + b->x1) / 2, y = (b->y0 + b->y1) / 2;
		if (w < 0.015f * f || w > 0.14f * f || t < 0.001f || t > 0.014f || w * (float)screenW < 4 * t * (float)screenH || (b->x0 >= l && b->x1 <= h) || (y > cornerTop && y < cornerLow && b->y0 > cornerTop && b->y1 < cornerLow))
			continue;
		if (y > 0.78f || (x > h && y > cornerLow) || (x > 1 - 0.2f * f && y < 0.42f))
			continue; /* there are bars that belong to the display */
		for (k = 0; k < panelsN && !touch(panels + k, b, 0); k++)
			;
		if (k < panelsN)
			continue;
		for (k = 0; k < n && !touch(to + k, b, 0.003f); k++)
			;
		if (k < n)
			join(to + k, b);
		else if (n < most)
			to[n++] = *b;
	}
	return n;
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
	int wide = a->v ? a->f == D3DFMT_INDEX32 : 0, seen = 0;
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
	seen = 1;
	for (i = 0; i < n; i++) {
		float l[2] = { 9, 9 }, h[2] = { -9, -9 };
		Box raw = { 1e6f, 1e6f, -1e6f, -1e6f };
		for (q = 0; q < 3; q++) {
			UINT e = a->g.t == D3DPT_TRIANGLELIST ? i * 3 + q : a->g.t == D3DPT_TRIANGLEFAN ? (q ? i + q : 0) : i + q;
			const float *p = (const float *)(v + (a->g.indexed ? wide ? ((const u32 *)x)[e] : ((const WORD *)x)[e] : e) * z);
			raw.x0 = p[0] < raw.x0 ? p[0] : raw.x0; raw.x1 = p[0] > raw.x1 ? p[0] : raw.x1;
			raw.y0 = p[1] < raw.y0 ? p[1] : raw.y0; raw.y1 = p[1] > raw.y1 ? p[1] : raw.y1;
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
		if (boxesN < sizeof boxes / sizeof boxes[0] && (h[0] - l[0] > 0.03f || h[1] - l[1] > 0.08f)) { /* not single letters */
			Box *b = boxes + boxesN, *o = boxesN ? b - 1 : NULL;
			b->x0 = 0.5f + 0.5f * l[0]; b->x1 = 0.5f + 0.5f * h[0];
			b->y0 = 0.5f - 0.5f * h[1]; b->y1 = 0.5f - 0.5f * l[1];
			rawBox[boxesN] = raw;
			if (!o || b->x0 != o->x0 || b->x1 != o->x1 || b->y0 != o->y0 || b->y1 != o->y1) /* the other half of the same */
				boxesN++;
		}
	}
end:
	if (lx) IDirect3DIndexBuffer9_Unlock(ib);
	if (ib) IDirect3DIndexBuffer9_Release(ib);
	if (lv) IDirect3DVertexBuffer9_Unlock(vb);
	if (vb) IDirect3DVertexBuffer9_Release(vb);
	if (!seen) /* rather nothing resized than a cover with holes */
		return n <= 2 && hudPass;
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

/* From here on everything is drawn in the size s around a place of the picture. */
static void sized(IDirect3DDevice9 *d, const float *by, IDirect3DVertexShader9 *move, const D3DVIEWPORT9 *v, float s, float ax, float ay)
{
	D3DVIEWPORT9 w = *v;
	float m[16];
	int k;
	if (hudSize <= 1) { /* a smaller picture there; this holds for whatever is drawn, in any way */
		w.Width = (DWORD)(screenW * s + 0.5f);
		w.Height = (DWORD)(screenH * s + 0.5f);
		w.X = (DWORD)((float)(screenW - w.Width) * ax);
		w.Y = (DWORD)((float)(screenH - w.Height) * ay);
		IDirect3DDevice9_SetViewport(d, &w);
		return;
	} /* a larger one would reach over the edge, which is not allowed */
	memcpy(m, by, sizeof m);
	for (k = 0; k < 4; k++) {
		m[k] = s * m[k] + (1 - s) * (2 * ax - 1) * m[12 + k];
		m[4 + k] = s * m[4 + k] + (1 - s) * (1 - 2 * ay) * m[12 + k];
	}
	if (move)
		IDirect3DDevice9_SetVertexShader(d, move);
	IDirect3DDevice9_SetVertexShaderConstantF(d, 3, m, 4);
}
static void sizedOff(IDirect3DDevice9 *d, IDirect3DVertexShader9 *move, const D3DVIEWPORT9 *v)
{
	if (hudSize <= 1)
		IDirect3DDevice9_SetViewport(d, v);
	else
		IDirect3DDevice9_SetVertexShaderConstantF(d, 3, now.m, 4);
	if (move)
		IDirect3DDevice9_SetVertexShader(d, setVs);
}
static void panelsDraw(IDirect3DDevice9 *d, const Any *a, const float *by, IDirect3DVertexShader9 *move, const D3DVIEWPORT9 *v, int all)
{
	u32 i;
	for (i = 0; i < panelsN; i++)
		if (all || panelAt[i].over) {
			sized(d, by, move, v, panelAt[i].s, panelAt[i].x, panelAt[i].y);
			parts(d, a, panels[i], panels, i, panelAt[i].s, panelAt[i].x, panelAt[i].y);
		}
}
static void quickDraw(IDirect3DDevice9 *d, const Any *a, const D3DVIEWPORT9 *v, float s)
{
	D3DVIEWPORT9 w = *v;
	u32 i;
	w.Width = (DWORD)(screenW * s + 0.5f);
	w.Height = (DWORD)(screenH * s + 0.5f);
	w.X = 0;
	w.Y = (screenH - w.Height) / 2;
	IDirect3DDevice9_SetViewport(d, &w);
	for (i = 0; i < 2; i++)
		parts(d, a, quickAt[i], panels, panelsN, s, 0, 0.5f);
}

/* in place of a draw; 0 when it is to be drawn as always */
static int hudDrawn(IDirect3DDevice9 *d, const Any *a, HRESULT *r)
{
	static const float one[16] = { 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1 };
	float s = hudSize, l, h;
	int placed = placedNow(), full;
	u32 i, n, first, quick;
	const float *by = placed ? one : now.m;
	IDirect3DVertexShader9 *move = NULL;
	D3DVIEWPORT9 v;
	Box held[PANELS + 8 + 5]; /* the panels, the quick menu, then what keeps its place: bars over monsters, the middle and its sides */
	if (!hudNow || (!hudGone && s == 1) || !now.onBack || !(now.flat || now.rhw))
		return 0;
	if (hudPass ? !now.done && now.before >= SCENE && now.deep : !now.done || (now.before < SCENE && now.deep < SCENE)) /* on the way there may be no scene, and the display is there all the same */
		return 0;
	full = screenW && screenH && SUCCEEDED(IDirect3DDevice9_GetViewport(d, &v)) && !v.X && !v.Y && v.Width == screenW && v.Height == screenH;
	if (hudGone) {
		*r = D3D_OK;
		if (now.rhw)
			return !hudPass;
		if (whole(d, a, by))
			return 0;
		if (full && (panelsN || quickOpen) && !(s > 1 && placed && !(move = mover(d)))) { /* what a sign says is not a part of the display, nor is a menu */
			IDirect3DDevice9_SetRenderState(d, D3DRS_SCISSORTESTENABLE, 1);
			if (panelsN) {
				panelsDraw(d, a, by, move, &v, 0);
				sizedOff(d, move, &v);
			}
			if (quickOpen) {
				quickDraw(d, a, &v, s < 1 ? s : 1);
				IDirect3DDevice9_SetViewport(d, &v);
			}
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
	boxesFrom = boxesN;
	if (!full || whole(d, a, by))
		return 0;
	if (s > 1 && placed && !(move = mover(d)))
		return 0;
	bands(&l, &h);
	n = panelsN;
	memcpy(held, panels, n * sizeof panels[0]);
	quick = quickOpen ? 2 : 0;
	if (quick) {
		held[n++] = quickAt[0];
		held[n++] = quickAt[1];
	}
	first = n;
	n += findBars(held + n, 8);
	held[n].x0 = l; held[n].y0 = 0; held[n].x1 = h; held[n++].y1 = 1;
	held[n].x0 = 0; held[n].y0 = cornerTop; held[n].x1 = l; held[n++].y1 = cornerLow;
	held[n].x0 = h; held[n].y0 = cornerTop; held[n].x1 = 1; held[n++].y1 = cornerLow;
	IDirect3DDevice9_SetRenderState(d, D3DRS_SCISSORTESTENABLE, 1);
	*r = D3D_OK;
	for (i = first; i < n; i++)
		parts(d, a, held[i], held, i, 1, 0, 0);
	for (i = 0; i < 4; i++) {
		Box b = { i & 1 ? h : 0, i & 2 ? cornerLow : 0, i & 1 ? 1 : l, i & 2 ? 1 : cornerTop };
		sized(d, by, move, &v, s, i & 1 ? 1 : 0, i & 2 ? 1 : 0);
		parts(d, a, b, held, n, s, i & 1 ? 1 : 0, i & 2 ? 1 : 0);
	}
	panelsDraw(d, a, by, move, &v, 1);
	if (quick)
		quickDraw(d, a, &v, s);
	sizedOff(d, move, &v);
	IDirect3DDevice9_SetRenderState(d, D3DRS_SCISSORTESTENABLE, 0);
	return 1;
}

static void eachPicture(IDirect3DDevice9 *d, DWORD tick)
{
	char old[sizeof zone];
	float size;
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
	panelKey();
	if (debugOn)
		debugKeys();
	findPanels();
	size = hudSize;
	hudLook(tick);
	if (hudSize != size) /* the pieces were measured for the other size, and are looked for anew in the next picture */
		panelsN = 0;
	panelShow(d, tick);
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
		D3DSURFACE_DESC z;
		now.onBack = b == t;
		if (t && b != t && SUCCEEDED(IDirect3DSurface9_GetDesc(t, &z)))
			lampW = z.Width, lampH = z.Height;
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
		streams++, leafStream = (u32)(UINT_PTR)b + at * 31;
	return IDirect3DDevice9_SetStreamSource(DEV(s), n, b, at, size);
}
static HRESULT WINAPI devIndices(Stand *s, IDirect3DIndexBuffer9 *b)
{
	leafIndex = (u32)(UINT_PTR)b;
	return IDirect3DDevice9_SetIndices(DEV(s), b);
}
static HRESULT WINAPI devPrim(Stand *s, D3DPRIMITIVETYPE t, UINT a, UINT n)
{
	Drawn g = { 0, t, 0, 0, 0, a, n };
	HRESULT r;
	int quiet, windy;
	beforeDraw(DEV(s));
	if (hudNow) {
		Any a = { .g = g };
		if (hudDrawn(DEV(s), &a, &r))
			return r;
	}
	quiet = skyDrawn(DEV(s), &g);
	shineDrawn(DEV(s), &g);
	windy = leafDrawn(DEV(s), &g);
	if (pondBusy && pondWanted)
		pondDraw(DEV(s), &g);
	if (solid.busy)
		solidDraw(DEV(s), &g);
	if (pondWanted && !water)
		fishBehind(DEV(s));
	if (!waterDrawn(DEV(s), &g, &r))
		r = IDirect3DDevice9_DrawPrimitive(DEV(s), t, a, n);
	leafBack(DEV(s), windy);
	if (quiet)
		IDirect3DDevice9_SetRenderState(DEV(s), D3DRS_ZWRITEENABLE, 1);
	return r;
}
static HRESULT WINAPI devIndexed(Stand *s, D3DPRIMITIVETYPE t, INT b, UINT m, UINT v, UINT a, UINT n)
{
	Drawn g = { 1, t, b, m, v, a, n };
	HRESULT r;
	int quiet, windy;
	beforeDraw(DEV(s));
	if (hudNow) {
		Any a = { .g = g };
		if (hudDrawn(DEV(s), &a, &r))
			return r;
	}
	quiet = skyDrawn(DEV(s), &g);
	shineDrawn(DEV(s), &g);
	windy = leafDrawn(DEV(s), &g);
	if (pondBusy && pondWanted)
		pondDraw(DEV(s), &g);
	if (solid.busy)
		solidDraw(DEV(s), &g);
	if (pondWanted && !water)
		fishBehind(DEV(s));
	if (!waterDrawn(DEV(s), &g, &r))
		r = IDirect3DDevice9_DrawIndexedPrimitive(DEV(s), t, b, m, v, a, n);
	leafBack(DEV(s), windy);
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
	for (i = 0; i < windVsN; i++)
		if (windVs[i].old == *out) {
			if (windVs[i].with)
				IDirect3DVertexShader9_Release(windVs[i].with);
			windVs[i] = windVs[--windVsN];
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
	int windy;
	beforeDraw(DEV(s));
	if (hudNow && v && hudDrawn(DEV(s), &a, &r))
		return r;
	windy = leafDrawn(DEV(s), &a.g);
	r = IDirect3DDevice9_DrawPrimitiveUP(DEV(s), t, n, v, z);
	leafBack(DEV(s), windy);
	return r;
}
static HRESULT WINAPI devIndexedUP(Stand *s, D3DPRIMITIVETYPE t, UINT m, UINT v, UINT n, const void *i, D3DFORMAT f, const void *d, UINT z)
{
	Any a = { { 1, t, 0, m, v, 0, n }, d, i, z, f };
	HRESULT r;
	int windy;
	beforeDraw(DEV(s));
	if (hudNow && d && hudDrawn(DEV(s), &a, &r))
		return r;
	windy = leafDrawn(DEV(s), &a.g);
	r = IDirect3DDevice9_DrawIndexedPrimitiveUP(DEV(s), t, m, v, n, i, f, d, z);
	leafBack(DEV(s), windy);
	return r;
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
	eachPicture(DEV(s), GetTickCount());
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
	if (!stage)
		leafUnder = t;
	if (t)
		t = swap(DEV(s), t, &part);
	if (stage < 4) {
		if (part & SKY_DARK)
			darkSky = frames;
		if (part & SKY_BRIGHT)
			brightSky = frames;
		skyWorld[stage] = part & (SKY_DARK | SKY_BRIGHT);
		part &= 0xff;
		skyAt[stage] = part >= SHINE ? SKY_NONE : part;
		shineAt[stage] = part == SHINE;
		snowAt[stage] = part == SNOW;
		leafAt[stage] = part == LEAF || part == LOW ? part : 0;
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
		vt[81] = devPrim; vt[82] = devIndexed; vt[104] = devIndices; vt[83] = devPrimUP; vt[84] = devIndexedUP; vt[87] = devDecl; vt[89] = devFVF; vt[94] = devConst; vt[100] = devStream;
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
		say("Hexam Editor runtime " LAYER ", %u textures to replace", knownN);
		exe = GetModuleHandleA(NULL);
		if ((b = readAll("debug.txt", NULL)) != NULL) {
			debugOn = 1;
			drop(b);
			say("debug: F5 free camera, F6 menu, F7 speed, F8 pause, F11 wireframe");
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
