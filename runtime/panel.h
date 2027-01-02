/* The debug menu: what F6 shows, over everything else. Letters are 5 by 7 dots,
   drawn as small rectangles, so that nothing has to be loaded for them. */

/* a letter is five columns, the lowest bit is at the top */
static const unsigned char letters[][5] = {
	{ 0, 0, 0, 0, 0 }, { 0, 0, 0x5f, 0, 0 }, { 0, 7, 0, 7, 0 }, { 0x14, 0x7f, 0x14, 0x7f, 0x14 }, /*   ! " # */
	{ 0x24, 0x2a, 0x7f, 0x2a, 0x12 }, { 0x23, 0x13, 8, 0x64, 0x62 }, { 0x36, 0x49, 0x55, 0x22, 0x50 }, { 0, 5, 3, 0, 0 }, /* $ % & ' */
	{ 0, 0x1c, 0x22, 0x41, 0 }, { 0, 0x41, 0x22, 0x1c, 0 }, { 0x14, 8, 0x3e, 8, 0x14 }, { 8, 8, 0x3e, 8, 8 }, /* ( ) * + */
	{ 0, 0x50, 0x30, 0, 0 }, { 8, 8, 8, 8, 8 }, { 0, 0x60, 0x60, 0, 0 }, { 0x20, 0x10, 8, 4, 2 }, /* , - . / */
	{ 0x3e, 0x51, 0x49, 0x45, 0x3e }, { 0, 0x42, 0x7f, 0x40, 0 }, { 0x42, 0x61, 0x51, 0x49, 0x46 }, { 0x21, 0x41, 0x45, 0x4b, 0x31 }, /* 0 1 2 3 */
	{ 0x18, 0x14, 0x12, 0x7f, 0x10 }, { 0x27, 0x45, 0x45, 0x45, 0x39 }, { 0x3c, 0x4a, 0x49, 0x49, 0x30 }, { 1, 0x71, 9, 5, 3 }, /* 4 5 6 7 */
	{ 0x36, 0x49, 0x49, 0x49, 0x36 }, { 6, 0x49, 0x49, 0x29, 0x1e }, { 0, 0x36, 0x36, 0, 0 }, { 0, 0x56, 0x36, 0, 0 }, /* 8 9 : ; */
	{ 8, 0x14, 0x22, 0x41, 0 }, { 0x14, 0x14, 0x14, 0x14, 0x14 }, { 0, 0x41, 0x22, 0x14, 8 }, { 2, 1, 0x51, 9, 6 }, /* < = > ? */
	{ 0x32, 0x49, 0x79, 0x41, 0x3e }, { 0x7e, 0x11, 0x11, 0x11, 0x7e }, { 0x7f, 0x49, 0x49, 0x49, 0x36 }, { 0x3e, 0x41, 0x41, 0x41, 0x22 }, /* @ A B C */
	{ 0x7f, 0x41, 0x41, 0x22, 0x1c }, { 0x7f, 0x49, 0x49, 0x49, 0x41 }, { 0x7f, 9, 9, 9, 1 }, { 0x3e, 0x41, 0x49, 0x49, 0x7a }, /* D E F G */
	{ 0x7f, 8, 8, 8, 0x7f }, { 0, 0x41, 0x7f, 0x41, 0 }, { 0x20, 0x40, 0x41, 0x3f, 1 }, { 0x7f, 8, 0x14, 0x22, 0x41 }, /* H I J K */
	{ 0x7f, 0x40, 0x40, 0x40, 0x40 }, { 0x7f, 2, 0x0c, 2, 0x7f }, { 0x7f, 4, 8, 0x10, 0x7f }, { 0x3e, 0x41, 0x41, 0x41, 0x3e }, /* L M N O */
	{ 0x7f, 9, 9, 9, 6 }, { 0x3e, 0x41, 0x51, 0x21, 0x5e }, { 0x7f, 9, 0x19, 0x29, 0x46 }, { 0x46, 0x49, 0x49, 0x49, 0x31 }, /* P Q R S */
	{ 1, 1, 0x7f, 1, 1 }, { 0x3f, 0x40, 0x40, 0x40, 0x3f }, { 0x1f, 0x20, 0x40, 0x20, 0x1f }, { 0x3f, 0x40, 0x38, 0x40, 0x3f }, /* T U V W */
	{ 0x63, 0x14, 8, 0x14, 0x63 }, { 7, 8, 0x70, 8, 7 }, { 0x61, 0x51, 0x49, 0x45, 0x43 }, { 0, 0x7f, 0x41, 0x41, 0 }, /* X Y Z [ */
	{ 2, 4, 8, 0x10, 0x20 }, { 0, 0x41, 0x41, 0x7f, 0 }, { 4, 2, 1, 2, 4 }, { 0x40, 0x40, 0x40, 0x40, 0x40 }, /* \ ] ^ _ */
	{ 0, 1, 2, 4, 0 }, { 0x20, 0x54, 0x54, 0x54, 0x78 }, { 0x7f, 0x48, 0x44, 0x44, 0x38 }, { 0x38, 0x44, 0x44, 0x44, 0x20 }, /* ` a b c */
	{ 0x38, 0x44, 0x44, 0x48, 0x7f }, { 0x38, 0x54, 0x54, 0x54, 0x18 }, { 8, 0x7e, 9, 1, 2 }, { 0x0c, 0x52, 0x52, 0x52, 0x3e }, /* d e f g */
	{ 0x7f, 8, 4, 4, 0x78 }, { 0, 0x44, 0x7d, 0x40, 0 }, { 0x20, 0x40, 0x44, 0x3d, 0 }, { 0x7f, 0x10, 0x28, 0x44, 0 }, /* h i j k */
	{ 0, 0x41, 0x7f, 0x40, 0 }, { 0x7c, 4, 0x18, 4, 0x78 }, { 0x7c, 8, 4, 4, 0x78 }, { 0x38, 0x44, 0x44, 0x44, 0x38 }, /* l m n o */
	{ 0x7c, 0x14, 0x14, 0x14, 8 }, { 8, 0x14, 0x14, 0x18, 0x7c }, { 0x7c, 8, 4, 4, 8 }, { 0x48, 0x54, 0x54, 0x54, 0x20 }, /* p q r s */
	{ 4, 0x3f, 0x44, 0x40, 0x20 }, { 0x3c, 0x40, 0x40, 0x20, 0x7c }, { 0x1c, 0x20, 0x40, 0x20, 0x1c }, { 0x3c, 0x40, 0x30, 0x40, 0x3c }, /* t u v w */
	{ 0x44, 0x28, 0x10, 0x28, 0x44 }, { 0x0c, 0x50, 0x50, 0x50, 0x3c }, { 0x44, 0x64, 0x54, 0x4c, 0x44 }, /* x y z */
};

typedef struct Dot { float x, y, z, w; DWORD colour; } Dot;
static Dot dots[6 * 512];
static u32 dotsN;

static void dotsOut(IDirect3DDevice9 *d)
{
	if (dotsN)
		IDirect3DDevice9_DrawPrimitiveUP(d, D3DPT_TRIANGLELIST, dotsN / 3, dots, sizeof(Dot));
	dotsN = 0;
}

static void box(IDirect3DDevice9 *d, int x, int y, int w, int h, DWORD colour)
{
	static const unsigned char at[6][2] = { { 0, 0 }, { 1, 0 }, { 1, 1 }, { 0, 0 }, { 1, 1 }, { 0, 1 } };
	u32 i;
	if (dotsN + 6 > sizeof dots / sizeof dots[0])
		dotsOut(d);
	for (i = 0; i < 6; i++) {
		Dot *t = &dots[dotsN++];
		t->x = (float)(x + at[i][0] * w) - 0.5f; /* Direct3D 9 means the middle of a dot */
		t->y = (float)(y + at[i][1] * h) - 0.5f;
		t->z = 0;
		t->w = 1;
		t->colour = colour;
	}
}

static void write(IDirect3DDevice9 *d, int x, int y, int size, DWORD colour, const char *s)
{
	int i, j, n;
	for (; *s; s++, x += 6 * size) {
		u32 c = (unsigned char)*s - 32u;
		if (c >= sizeof letters / sizeof letters[0])
			c = '?' - 32;
		for (i = 0; i < 5; i++)
			for (j = 0; j < 7; j += n + 1) {
				for (n = 0; j + n < 7 && letters[c][i] >> (j + n) & 1; n++)
					;
				if (n)
					box(d, x + i * size, y + j * size, size, n * size, colour);
			}
	}
}

#define PANEL_LINES 16
static char panelText[PANEL_LINES][64];
static u32 panelN;
static DWORD panelUntil; /* a note goes away by itself */
static int panelOpen;

static void panelLine(const char *f, ...)
{
	char b[1025];
	va_list a;
	if (panelN >= PANEL_LINES)
		return;
	va_start(a, f);
	wvsprintfA(b, f, a);
	va_end(a);
	lstrcpynA(panelText[panelN++], b, sizeof panelText[0]);
}

/* The first line is a heading. In the others a tab parts the name from what it is. */
static void panelDraw(IDirect3DDevice9 *d)
{
	static const DWORD plainPixel[] = { 0xffff0200, 0x0200001f, 0x80000000, 0x900f0000, 0x02000001, 0x800f0800, 0x90e40000, 0x0000ffff }; /* the colour as it comes */
	IDirect3DSurface9 *back = NULL, *rt = NULL, *ds = NULL;
	D3DSURFACE_DESC b;
	D3DVIEWPORT9 v = { 0, 0, 0, 0, 0, 1 };
	int size, wide = 0, x, y;
	u32 i, k;
	if (!panelPs && FAILED(IDirect3DDevice9_CreatePixelShader(d, plainPixel, &panelPs)))
		panelPs = NULL;
	if (!panelN || !panelPs || FAILED(IDirect3DDevice9_GetBackBuffer(d, 0, 0, D3DBACKBUFFER_TYPE_MONO, &back)))
		return;
	IDirect3DSurface9_GetDesc(back, &b);
	size = b.Height < 960 ? 1 : (int)b.Height / 480;
	if (b.Height >= 700 && size < 2)
		size = 2;
	for (i = 0; i < panelN; i++) {
		const char *t = panelText[i];
		int n = 0;
		for (; *t; t++)
			n = *t == '\t' ? 11 : n + 1;
		if (n > wide)
			wide = n;
	}
	x = 14 * size;
	y = (int)b.Height * 3 / 10;
	keep(d);
	if (FAILED(IDirect3DDevice9_GetRenderTarget(d, 0, &rt)))
		rt = NULL;
	if (FAILED(IDirect3DDevice9_GetDepthStencilSurface(d, &ds)))
		ds = NULL;
	if (SUCCEEDED(IDirect3DDevice9_BeginScene(d))) {
		IDirect3DDevice9_SetRenderTarget(d, 0, back);
		IDirect3DDevice9_SetDepthStencilSurface(d, NULL);
		for (i = 0; i < PLAIN; i++)
			IDirect3DDevice9_SetRenderState(d, plain[i][0], plain[i][1]);
		IDirect3DDevice9_SetRenderState(d, D3DRS_ALPHABLENDENABLE, 1);
		IDirect3DDevice9_SetRenderState(d, D3DRS_SRCBLEND, D3DBLEND_SRCALPHA);
		IDirect3DDevice9_SetRenderState(d, D3DRS_DESTBLEND, D3DBLEND_INVSRCALPHA);
		v.Width = b.Width;
		v.Height = b.Height;
		IDirect3DDevice9_SetViewport(d, &v);
		IDirect3DDevice9_SetVertexShader(d, NULL);
		IDirect3DDevice9_SetPixelShader(d, panelPs);
		IDirect3DDevice9_SetFVF(d, D3DFVF_XYZRHW | D3DFVF_DIFFUSE);
		box(d, x, y, (wide * 6 + 13) * size, ((int)panelN * 11 + 15) * size, 0xd8101418);
		box(d, x, y, 2 * size, ((int)panelN * 11 + 15) * size, 0xffe0a030);
		for (i = 0; i < panelN; i++) {
			char left[64], *t;
			int at = y + (7 + (int)i * 11 + (i ? 3 : 0)) * size;
			lstrcpynA(left, panelText[i], sizeof left);
			for (t = left; *t && *t != '\t'; t++)
				;
			k = *t == '\t';
			*t = 0;
			write(d, x + 8 * size, at, size, i ? k ? 0xffe0a030 : 0xffe8e8e8 : 0xffffffff, left);
			if (k)
				write(d, x + (8 + 11 * 6) * size, at, size, 0xffe8e8e8, t + 1);
		}
		dotsOut(d);
		if (rt)
			IDirect3DDevice9_SetRenderTarget(d, 0, rt);
		IDirect3DDevice9_SetDepthStencilSurface(d, ds);
		IDirect3DDevice9_EndScene(d);
	}
	putBack(d);
	if (rt)
		IDirect3DSurface9_Release(rt);
	if (ds)
		IDirect3DSurface9_Release(ds);
	IDirect3DSurface9_Release(back);
}
