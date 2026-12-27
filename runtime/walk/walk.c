/* Walking in first person, see walk.go. The game's camera behind the hero stays
   as it is, with its controls. Once a picture, after it has moved, the view is
   put to the eyes of the hero, looking where the mouse or the right stick says.
   Before the camera moves again it gets its own place back.
   Built by build.sh for address 0; walk.go fills in the table and moves it. */
typedef unsigned u32;
typedef unsigned char u8;

/* What a function of the game may change. It needs all the registers for
   numbers for itself: one that still holds something here makes its results,
   and then the picture. */
#define GAME "memory", "cc", "st", "st(1)", "st(2)", "st(3)", "st(4)", "st(5)", "st(6)", "st(7)"

enum { WIDE = 7 };
struct Mem { int on, active, held, cam; float yaw, pitch, side, saved[16], mine[3]; u32 hidden; int keys, why, kind; u32 going; int fresh; float at[3];
	struct { u32 cam, view; float was, mine; } wide[WIDE]; u32 spare[2];
	int free; float turn, tilt, far, near, zoom, spot[3]; int wheel, live, third, held3;
	int dx, dy, sx, sy, quiet; float stale[2]; /* the mouse itself, see hands() */
	struct { u32 moves, wheels, seen; float want, dist; u32 bad; } note; int reset; /* for the log, see mouseCamera in d3d9.c */
	struct { int asked, was, blur, idle; u32 cam; float left, close, from[5], last[5]; } way; /* from one view to the other, see onTheWay() */
	int layer; }; /* d3d9.c is there and says it does the blur */
_Static_assert(__builtin_offsetof(struct Mem, note) == 340, "tell d3d9.c");
_Static_assert(__builtin_offsetof(struct Mem, way.blur) == 376 && __builtin_offsetof(struct Mem, layer) == 436, "tell d3d9.c too");
_Static_assert(sizeof(struct Mem) <= 512, "more than walk.go makes sure of"); /* the camera around the hero, see around() */ /* the field of view that each camera has by itself */ /* the last three are for the log */
enum { SHOWN, OFF, NOT_IN_CHARGE, NO_CAMERA, OTHER_CAMERA, OTHER_KIND, NO_HERO, ANIMATION };

extern u32 table[]; /* in walk.s */
#define MEM ((struct Mem *)table[0])
#define GLOBAL(i) (*(u32 *)table[i]) /* 1 the switch of first person, 2 the cameras, 3 the party, 4 the controls */
enum { CONFIG = 5, RELEASE, SET, CLEAR, WEAPON, WEAPON_OK, MAY, TURN, REVEAL = 15, WIDER = 21, WIDER_EYES, CLEAR_WAY, MOUSE, WALK, ENTER, BLUR, SCENE };
#define NUMBER(i) (*(float *)&table[i])
#define U(p, o) (*(u32 *)((u32)(p) + (o)))
#define F(p, o) (*(float *)((u32)(p) + (o)))
#define B(p, o) (*(u8 *)((u32)(p) + (o)))

static u32 virt(u32 obj, u32 slot) /* thiscall without arguments */
{
	u32 r, c = obj, d;
	__asm__ volatile("call *%3" : "=a"(r), "+c"(c), "=d"(d) : "r"(U(U(obj, 0), slot)) : GAME);
	return r;
}
static float config(u32 cam, u32 id)
{
	float r = 0;
	u32 a = id, c, d;
	if (!U(cam, 0x38) || !(c = U(U(cam, 0x38), 8)))
		return 0;
	__asm__ volatile("call *%4\n\tfstps %0" : "=m"(r), "+a"(a), "+c"(c), "=d"(d) : "S"(table[CONFIG]) : GAME);
	return r;
}
/* the bit of a model that keeps it out of the picture */
static void bit(u32 node, int show)
{
	u32 a = 4, c, d, f = table[show ? CLEAR : SET];
	/* The game stops the animation of a model that is out of the picture, and
	   the animation is what moves the hero. Another bit lets it go on. */
	if (!show && !(U(node, 0x34) & 0x20)) {
		U(node, 0x34) |= 0x20;
		MEM->going = node;
	} else if (show && MEM->going == node) {
		U(node, 0x34) &= ~0x20u;
		MEM->going = 0;
	}
	if ((U(node, 0x34) & 4 ? 0 : 1) == show)
		return;
	if (show)
		__asm__ volatile("call *%3" : "+a"(a), "=c"(c), "=d"(d) : "S"(f), "D"(node) : GAME);
	else
		__asm__ volatile("push $4\n\tcall *%3" : "+a"(a), "=c"(c), "=d"(d) : "S"(f), "D"(node) : GAME);
}

static void seen(u32 hero, int show, int hand) //the hero, and what is in their hands 
{
	u32 p = U(hero, 0x58), w = U(hero, 0xc0), a, c, d;
	if (p && (p = U(p, 0x10)) && (p = U(p, 0x44)) && (p = U(p, 0xb4)) && (p = U(p, 8)))
		bit(p, show);
	if (!w || (B(w, 0x3b8) & 2 ? 1 : 0) == hand)
		return;
	if (hand) {
		a = w;
		__asm__ volatile("call *%3" : "+a"(a), "=c"(c), "=d"(d) : "S"(table[WEAPON_OK]) : GAME);
		if (!(a & 255))
			return;
	}
	c = w;
	__asm__ volatile("push %3\n\tcall *%4" : "=a"(a), "+c"(c), "=d"(d) : "r"(hand), "S"(table[WEAPON]) : GAME);
}
/* shows the hero again that was hidden, if there still is one */
static void back(struct Mem *m)
{
	u32 g = GLOBAL(3), i;
	if (m->hidden && g)
		for (i = 0; i < 4; i++)
			if (U(g, 0x90 + 12 * i) == m->hidden) {
				seen(m->hidden, 1, 1);
				break;
			}
	m->hidden = 0;
}

void before(u32 cam)
{
	struct Mem *m = MEM;
	u32 r = U(cam, 0x34), i;
	for (i = 0; i < WIDE; i++)
		if (m->wide[i].cam == cam) {
			if (r && F(r, 0xd0) == m->wide[i].mine) {
				F(r, 0xd0) = m->wide[i].was;
				++*(unsigned short *)(r + 0x2c);
			}
			m->wide[i].cam = 0;
		}
	if (!m->held || (u32)m->cam != cam)
		return;
	m->held = 0;
	if (!r || F(r, 0xc0) != m->mine[0] || F(r, 0xc4) != m->mine[1] || F(r, 0xc8) != m->mine[2])
		return;
	for (i = 0; i < 16; i++)
		F(r, 0x90 + 4 * i) = m->saved[i];
	++*(unsigned short *)(r + 0x2c);
}

/* What the camera does, 0 is following the hero around. On its way there from
   something else it counts as there already. */
static int kindOf(u32 cam)
{
	u32 s = U(cam, 0x3c), g;
	int k = s ? (int)virt(s, 0x10) : -1;
	if (k == 0x13 && (g = U(cam, 0x40)) && (g = U(g, 0x1c)) && (g = U(g, 0x14)))
		k = virt(g, 0x10);
	return k;
}

/* Those where the player walks: behind the hero, along a path, and in houses,
   where the camera has a place of its own. Not in scenes. */
static int walking(int kind)
{
	return kind == 0 || (kind >= 7 && kind <= 9) || kind == 14 || kind == 15 || kind == 18;
}

/* a fight, and one with a boss; 13 is the game's own first person for those who shoot */
static int fight(int kind)
{
	return kind == 1 || kind == 2;
}
/* Ailish and Elco, who shoot */
static int shoots(u32 hero)
{
	u32 d = hero ? U(hero, 0x90) : 0;
	return d && (B(d, 0x58) & 0xf0) == 0x20;
}

/* the hero, when the picture is to be seen with their eyes, or from around */
static u32 who(struct Mem *m, u32 cam, int around)
{
	u32 t = U(cam, 0xb8), ref[3], c, d, a, hero; /* also while an animation plays: the view does not jump then */
	if (!t)
		t = U(cam, 0xb4);
	m->why = OFF;
	if (!m->on && !around)
		return 0;
	m->why = NO_CAMERA;
	if (!U(cam, 0x3c) || !t || !U(cam, 0x34) || !GLOBAL(2))
		return 0;
	m->why = OTHER_CAMERA;
	if (U(GLOBAL(2), 0x20) != cam)
		return 0;
	m->why = OTHER_KIND;
	m->kind = kindOf(cam);
	if (!walking(m->kind) && !fight(m->kind))
		return 0;
	m->why = NO_HERO;
	c = t;
	__asm__ volatile("push %3\n\tcall *%4" : "=a"(a), "+c"(c), "=d"(d) : "r"(ref), "S"(U(U(t, 0), 0x30)) : GAME);
	hero = ref[0];
	c = (u32)ref;
	__asm__ volatile("call *%3" : "=a"(a), "+c"(c), "=d"(d) : "S"(table[RELEASE]) : GAME);
	if ((!hero || m->kind) && GLOBAL(4))
		hero = U(GLOBAL(4), 0x248); /* a camera with a place of its own can look at something else */
	if (!hero || !U(hero, 0x90) || !U(hero, 0x44))
		return 0;
	if (!around && fight(m->kind) && shoots(hero))
		return 0; /* they have a first person view of their own, and are seen when they fight without it */
	m->why = SHOWN;
	return hero;
}

#define PI 3.14159265f

/* What the mouse says, or else the stick, chosen as the game does; in radians. */
static void looks(u32 cam, float dt, float *x, float *y)
{
	u32 i = 0x64;
	float k;
	if (U(cam, 0x80) == 1 || (!U(cam, 0x80) && !((U(cam, 0x64) | U(cam, 0x6c)) << 1)))
		i = 0x70;
	k = config(cam, 0x95);
	*x = (k > 0.01f ? k : 2) * (F(cam, i) != 0 ? F(cam, i) : F(cam, i ^ 0x14)) * dt; /* 0x64 and 0x70 */
	k = config(cam, 0x94);
	*y = (k > 0.01f ? k : 2) * F(cam, i == 0x64 ? 0x6c : 0x74) * dt;
}
static float limit(float v, float lo, float hi)
{
	return v < lo ? lo : v > hi ? hi : v;
}
static float round_(float a)
{
	return a > PI ? a - 2 * PI : a < -PI ? a + 2 * PI : a;
}
/* The mouse, as the device tells it, for the camera around the hero. What the
   game makes of it does not always reach its camera: that can be switched off,
   and the numbers depend on the controls that were chosen. From there comes only
   which way is which, and the stick, while the mouse rests. */
static void hands(struct Mem *m, u32 cam, float dt, float *x, float *y)
{
	float k = 0.003f * NUMBER(MOUSE), a, b;
	looks(cam, dt, &a, &b);
	if (m->dx || m->dy) {
		if (m->dx && a != 0)
			m->sx = (m->dx > 0) == (a > 0) ? 1 : -1;
		if (m->dy && b != 0)
			m->sy = (m->dy > 0) == (m->side * b > 0) ? 1 : -1;
		*x = k * m->dx * (m->sx ? m->sx : 1);
		*y = k * m->dy * (m->sy ? m->sy : -1);
		m->note.moves++;
		m->dx = m->dy = 0;
		m->quiet = 60;
		return;
	}
	*x = *y = 0;
	if (m->quiet > 0) { /* what is left there now is not the stick */
		m->quiet--;
		m->stale[0] = F(cam, 0x64) + F(cam, 0x70);
		m->stale[1] = F(cam, 0x6c) + F(cam, 0x74);
		return;
	}
	if (F(cam, 0x64) + F(cam, 0x70) != m->stale[0]) {
		*x = a * NUMBER(MOUSE);
		m->stale[0] = 0;
	}
	if (F(cam, 0x6c) + F(cam, 0x74) != m->stale[1]) {
		*y = m->side * b * NUMBER(MOUSE);
		m->stale[1] = 0;
	}
}

static int wall(u32 cam, const float *from, const float *w, float far) //wall check
{
	float to[3], part = 1;
	u32 a = cam, c, d;
	int i;
	for (i = 0; i < 3; i++)
		to[i] = from[i] - w[8 + i] * far;
	__asm__ volatile("push %3\n\tpush %4\n\tpush %5\n\tcall *%6" : "+a"(a), "=c"(c), "=d"(d) : "r"(&part), "r"(to), "r"(from), "m"(table[CLEAR_WAY]) : GAME);
	return a & 255;
}

#define CLOSEST 1.5f //how close the camera can be
static float room(u32 cam, const float *from, const float *w, float far)
{
	float lo = CLOSEST, hi = far, k;
	int i;
	if (far <= lo || !wall(cam, from, w, far))
		return far;
	if (wall(cam, from, w, lo))
		return wall(cam, from, w, 0.4f) ? far < 3 ? far : 3 : lo;
	for (i = 0; i < 5; i++) {
		k = (lo + hi) / 2;
		if (wall(cam, from, w, k))
			hi = k;
		else
			lo = k;
	}
	return lo;
}
static float side(const float *w)
{
	return w[0] * (w[5] * w[10] - w[6] * w[9]) + w[1] * (w[6] * w[8] - w[4] * w[10]) + w[2] * (w[4] * w[9] - w[5] * w[8]) < 0 ? -1 : 1;
}
/* remembers the view of the game, if it still is there, and turns it; the place comes after */
static void turnTo(struct Mem *m, u32 cam, float *w, float yaw, float pitch)
{
	float sy = __builtin_sinf(yaw), cy = __builtin_cosf(yaw), sp = __builtin_sinf(pitch), cp = __builtin_cosf(pitch);
	int i;
	if (!m->held || (u32)m->cam != cam)
		for (i = 0; i < 16; i++)
			m->saved[i] = w[i];
	m->held = 1;
	m->cam = cam;
	w[0] = cy * m->side; w[1] = 0; w[2] = -sy * m->side;
	w[4] = -sp * sy; w[5] = cp; w[6] = -sp * cy;
	w[8] = cp * sy; w[9] = sp; w[10] = cp * cy;
}

static int sound(const float *v, float most)
{
	return (*(const u32 *)v & 0x7fffffff) <= *(u32 *)&most;
}
static int placed(struct Mem *m, u32 r, float *w)
{
	int i, good = 1;
	for (i = 0; i < 16; i++)
		if ((i & 3) != 3)
			good &= sound(w + i, i < 12 ? 1.01f : 1e6f);
	if (!good) { /* never show nothing at all: the view of the game stays, and all begins again */
		for (i = 0; i < 16; i++)
			w[i] = m->saved[i];
		m->held = m->free = 0;
		m->turn = m->tilt = m->yaw = m->pitch = m->near = m->far = m->zoom = 0;
		m->fresh = 1;
		m->note.bad++;
		return 0;
	}
	for (i = 0; i < 3; i++)
		m->mine[i] = w[12 + i];
	++*(unsigned short *)(r + 0x2c);
	return 1;
}

static void face(u32 hero, float yaw)
{
	u32 pad = GLOBAL(4), p = U(hero, 0x8c), a, c, d, s = U(hero, 0x90);
	float dir[3];
	dir[0] = __builtin_sinf(yaw); dir[1] = 0; dir[2] = __builtin_cosf(yaw);
	if (!pad || !p || U(pad, 0x248) != hero || (U(pad, 0x230) | U(pad, 0x238)) << 1 || F(p, 0x3c) * dir[0] + F(p, 0x44) * dir[2] >= 0.999f)
		return;
	a = U(hero, 0x130);
	if (a && (B(a, 0x131) == 2 || B(a, 0x131) == 3))
		return; /* a script plays an animation; the camera stays where it is, and so does the hero */
	__asm__ volatile("call *%3" : "=a"(a), "=c"(c), "=d"(d) : "D"(table[MAY]), "S"(s) : GAME);
	if (!(a & 255))
		return;
	a = (u32)dir;
	__asm__ volatile("push $1\n\tcall *%3" : "+a"(a), "=c"(c), "=d"(d) : "S"(table[TURN]), "D"(p) : GAME);
}

/* The mouse moves the camera around the hero, in and out of fights. The camera
   of the game goes on by itself and says how far away it wants to be. From the
   first move of the mouse the picture is taken from here, until the key that
   brings the camera back is pressed. Walls come in between as they do for the
   game: it tells how much of the way from the hero is clear. */
static void around(u32 cam, float dt)
{
	struct Mem *m = MEM;
	u32 ctl = GLOBAL(1), hero, r, p, a, c, d;
	float x, y, k, far, from[3], to[3], *w;
	int i, why = m->why;
	if (NUMBER(MOUSE) == 0 || !ctl || U(ctl, 0xc) != cam + 0x2c)
		return;
	hero = who(m, cam, 1);
	m->why = why;
	if (!hero)
		return;
	r = U(cam, 0x34);
	w = &F(r, 0x90);
	m->side = side(w);
	hands(m, cam, dt, &x, &y);
	i = F(cam, 0x78) > 0.5f;
	if (i && !m->reset) { //pressed just now
		m->reset = 1;
		m->free = 0;
		m->zoom = 1;
		return;
	}
	m->reset = i;
	m->live = 3; //mouse wheel control
	if (!m->free && x == 0 && y == 0 && !m->wheel && !(m->third && fight(m->kind) && shoots(hero)))
		return;
	p = U(hero, 0x44) + 0x18;
	for (k = 0, i = 0; i < 3; i++) {
		from[i] = F(p, 4 * i);
		k += (from[i] - m->spot[i]) * (from[i] - m->spot[i]);
		m->spot[i] = from[i];
	}
	if (U(hero, 0x4c))
		from[1] += F(U(hero, 0x4c), 0x6c);
	for (i = 0; i < 3; i++)
		to[i] = from[i] - w[12 + i];
	a = !m->free;
	c = !a && k > 36; //in another place it is behind the hero
	k = __builtin_sqrtf(to[0] * to[0] + to[2] * to[2]);
	d = m->kind > 2; //the camera inside can be far away 
	if (a) {
		m->near = __builtin_sqrtf(k * k + to[1] * to[1]);
		m->far = limit(m->near, 3.5f, d ? 5 : 9);
		m->turn = __builtin_atan2f(to[0], to[2]);
		m->tilt = __builtin_atan2f(to[1], k);
		c = k < 0.5f; //Proper head level POV
		m->free = 1;
		if (!(m->zoom > 0) || !sound(&m->zoom, 100))
			m->zoom = 1;
	}
	if (c && U(hero, 0x8c)) {
		m->turn = __builtin_atan2f(F(U(hero, 0x8c), 0x3c), F(U(hero, 0x8c), 0x44));
		m->tilt = -0.25f;
	}
	k = m->wheel / 120.0f; //one step of the wheel is an eighth 
	m->wheel = 0;
	m->zoom = limit(m->zoom * (1 - limit(k, -4, 4) * 0.125f), 0.1f, 4);
	k = limit(m->far * m->zoom, CLOSEST, d && m->far * m->zoom > 9 ? 9 : 16);
	m->zoom = k / m->far;
	far = k;
	m->turn = round_(m->turn - x);
	m->tilt = limit(m->tilt + y, -1.3f, 0.6f);
	turnTo(m, cam, w, m->turn, m->tilt);
	k = room(cam, from, w, far);
	m->note.seen++;
	m->note.want = far;
	m->note.dist = k;
	m->near = k < m->near ? k : limit(m->near + 12 * dt, 0, k); //closer at once, away slowly
	for (i = 0; i < 3; i++)
		w[12 + i] = from[i] - w[8 + i] * m->near;
	placed(m, r, w);
	if (fight(m->kind) && shoots(hero))
		face(hero, m->turn);
}

/* From behind the hero to their eyes and back, as the original does it: the
   view moves there in a moment, and what was seen before stays in the picture
   for a while. Both views are worked out as always, and the picture is taken
   from between them. How long it takes is in the settings of the camera. */
#define NEAR_HERO 0.9f
static void blur(struct Mem *m, float much)
{
	u32 a, c = GLOBAL(SCENE), d;
	int was = m->way.blur;
	/* For the blur of the game all of the picture is drawn somewhere else, and
	   the layer would lose sight of it, with the display and all the effects. */
	m->way.blur = much > 0 ? m->layer ? 2 : 1 : 0;
	if (was != 1 && m->way.blur != 1)
		return;
	if (m->way.blur == 2)
		much = 0;
	if (c)
		__asm__ volatile("push %3\n\tcall *%4" : "=a"(a), "+c"(c), "=d"(d) : "r"(*(u32 *)&much), "S"(table[BLUR]) : GAME);
}
static void arrived(struct Mem *m)
{
	m->way.left = 0;
	if (m->way.blur)
		blur(m, 0);
	if (!m->active && m->hidden)
		back(m);
}

static float onTheWay(struct Mem *m, u32 cam, float dt)
{
	u32 ctl = GLOBAL(1), r = U(cam, 0x34), hero, p;
	int now = m->active && (u32)m->cam == cam, why = m->why, kind = m->kind, i;
	float eye[3], to[5], *w, k, s = 1, time;
	if (!ctl || U(ctl, 0xc) != cam + 0x2c || !r) {
		if ((m->way.blur || m->way.left > 0 || (!m->active && m->hidden)) && ++m->way.idle > 10)
			arrived(m); // another camera has taken over
		return now;
	}
	m->way.idle = 0;
	hero = who(m, cam, 1);
	m->why = why;
	m->kind = kind;
	if (!hero) {
		m->way.asked = 0;
		m->way.cam = 0;
		arrived(m);
		return now;
	}
	w = &F(r, 0x90);
	p = U(hero, 0x44) + 0x18;
	for (i = 0; i < 3; i++)
		eye[i] = F(p, 4 * i);
	if (U(hero, 0x4c))
		eye[1] += F(U(hero, 0x4c), 0x6c);
	for (i = 0; i < 3; i++)
		to[i] = w[12 + i];
	to[3] = __builtin_atan2f(w[8], w[10]);
	to[4] = __builtin_atan2f(w[9], __builtin_sqrtf(w[8] * w[8] + w[10] * w[10]));
	time = config(cam, 0xbe);
	if (!(time > 0.05f && time < 3))
		time = 0.4f;
	if (m->way.asked && now != m->way.was && m->way.cam == cam) {
		for (k = 0, i = 0; i < 3; i++) {
			m->way.from[i] = m->way.last[i] - eye[i]; //it goes along with the hero
			k += (m->way.last[i] - to[i]) * (m->way.last[i] - to[i]);
		}
		m->way.from[3] = m->way.last[3];
		m->way.from[4] = m->way.last[4];
		if (k < 400) { //else it is another place
			m->way.left = time;
			blur(m, 0.5f);
		}
	}
	m->way.asked = 0;
	if (m->way.left > 0) {
		m->way.left -= dt;
		if (m->way.left > 0) {
			s = limit(1 - m->way.left / time, 0, 1);
			s = s * s * (3 - 2 * s);
			for (i = 0; i < 3; i++)
				to[i] = eye[i] + m->way.from[i] + (to[i] - eye[i] - m->way.from[i]) * s;
			to[3] = round_(m->way.from[3] + round_(to[3] - m->way.from[3]) * s);
			to[4] = m->way.from[4] + (to[4] - m->way.from[4]) * s;
			if (!m->held || (u32)m->cam != cam)
				m->side = side(w);
			turnTo(m, cam, w, to[3], to[4]);
			for (i = 0; i < 3; i++)
				w[12 + i] = to[i];
			if (!placed(m, r, w)) {
				m->way.cam = 0;
				arrived(m);
				return now;
			}
		} else
			arrived(m);
	}
	for (k = 0, i = 0; i < 5; i++) {
		m->way.last[i] = to[i];
		if (i < 3)
			k += (to[i] - eye[i]) * (to[i] - eye[i]);
	}
	m->way.close = __builtin_sqrtf(k);
	m->way.cam = cam;
	m->way.was = now;
	if (!now && m->hidden && m->way.close > NEAR_HERO)
		back(m);
	if (now && !m->hidden && m->way.close <= NEAR_HERO) {
		m->hidden = hero;
		seen(hero, 0, fight(kind));
	}
	return now ? s : 1 - s;
}

static int eyes(u32 cam, float dt)
{
	struct Mem *m = MEM;
	u32 ctl = GLOBAL(1), hero, r, i, p;
	float *w, k, x, y;
	if (!ctl || U(ctl, 0xc) != cam + 0x2c) {
		if (m->on && GLOBAL(2) && U(GLOBAL(2), 0x20) == cam)
			m->why = NOT_IN_CHARGE;
		return 0;
	}
	hero = who(m, cam, 0);
	if (!hero) {
		if (m->active && !m->way.asked) //else when the view is far enough away
			back(m);
		m->active = 0;
		return 0;
	}
	r = U(cam, 0x34);
	w = &F(r, 0x90);
	p = U(hero, 0x44) + 0x18;
	for (k = 0, i = 0; i < 3; i++)
		k += (F(p, 4 * i) - m->at[i]) * (F(p, 4 * i) - m->at[i]);
	if (m->fresh || k > 36) { //begins level: the way the camera did, or in another place the way the hero does
		m->yaw = __builtin_atan2f(w[8], w[10]);
		if (!m->fresh && U(hero, 0x8c))
			m->yaw = __builtin_atan2f(F(U(hero, 0x8c), 0x3c), F(U(hero, 0x8c), 0x44));
		m->pitch = 0;
		if (m->fresh && m->free && NUMBER(MOUSE) != 0) {
			m->yaw = m->turn;
			m->pitch = m->tilt;
		}
		m->fresh = 0;
	}
	for (i = 0; i < 3; i++)
		m->at[i] = F(p, 4 * i);
	if (!m->active || (u32)m->cam != cam) {
		m->side = side(w);
		m->active = 1;
		m->cam = cam;
	}
	if (NUMBER(MOUSE) != 0) {
		m->live = 3;
		hands(m, cam, dt, &x, &y);
	} else {
		looks(cam, dt, &x, &y);
		y *= m->side;
	}
	m->yaw = round_(m->yaw - x);
	m->pitch = limit(m->pitch + y, -1.5f, 1.5f);
	turnTo(m, cam, w, m->yaw, m->pitch);
	m->turn = m->yaw; // afterwards the camera around the hero goes on from here
	m->tilt = limit(m->pitch, -1.3f, 0.6f);
	for (i = 0; i < 3; i++)
		w[12 + i] = F(p, 4 * i);
	if (U(hero, 0x4c))
		w[13] += F(U(hero, 0x4c), 0x6c);
	placed(m, r, w);
	if (m->hidden != hero || ((m->way.asked || m->way.left > 0) && m->way.close > NEAR_HERO))
		back(m); /* going POV the hero is still to be seen */
	if (!((m->way.asked || m->way.left > 0) && m->way.close > NEAR_HERO)) {
		m->hidden = hero;
		seen(hero, 0, fight(m->kind)); //POV weapon visible
	}
	face(hero, m->yaw);
	return 1;
}

static void fightKey(struct Mem *m, u32 cam) //In combat
{
	u32 pad = GLOBAL(4), hero, now, ctl = GLOBAL(1);
	int kind;
	if (!table[WALK] || !pad || !ctl || U(ctl, 0xc) != cam + 0x2c)
		return;
	now = U(pad, 0xe4) == 1 || U(pad, 0xe4) == 2; // pressed, held 
	kind = kindOf(cam);
	if (now && !m->held3 && (fight(kind) || kind == 13) && (hero = U(pad, 0x248))) {
		if (shoots(hero)) {
			m->third = !m->third;
			m->free = 0;
		} else {
			m->on = m->fresh = !m->on;
			m->way.asked = 1;
		}
	}
	m->held3 = now;
}

int denied(void)
{
	return MEM->third;
}

int wheel(int x, int y, int z) //mouse wheel control
{
	struct Mem *m = MEM;
	if (m->live <= 0) {
		m->dx = m->dy = 0;
		return 0;
	}
	m->live--;
	m->dx += x;
	m->dy += y;
	if (m->active)
		return 0;
	m->wheel += z;
	m->note.wheels += z != 0;
	return 1;
}

void after(u32 cam, float dt) //Reset FOV
{
	struct Mem *m = MEM;
	u32 ctl = GLOBAL(1), r = U(cam, 0x34), i;
	int kind;
	float k, a, own, part;
	fightKey(m, cam);
	if (!eyes(cam, dt))
		around(cam, dt);
	part = table[WALK] ? onTheWay(m, cam, dt) : 0;
	if (!ctl || U(ctl, 0xc) != cam + 0x2c || !r)
		return;
	kind = kindOf(cam);
	if (kind < 0 || kind == 4 || kind == 5 || kind == 10 || kind > 15)
		if (kind != 18)
			return;
	if (kind == 3 || kind == 13)
		part = 1;
	a = F(r, 0xd0);
	if (!(NUMBER(WIDER) > 0 && part < 1) && !(NUMBER(WIDER_EYES) > 0 && part > 0))
		return;
	if (!(a > .05f && a < 3))
		return;
	own = config(cam, 4);
	if (!(own > 50 && own < 85))
		own = 65;
	own *= 3.14159265f / 360;
	own = __builtin_sinf(own) / __builtin_cosf(own); //the tangent of half the angle, as are the two that were chosen
	k = NUMBER(WIDER) > 0 ? NUMBER(WIDER) : own;
	k += ((NUMBER(WIDER_EYES) > 0 ? NUMBER(WIDER_EYES) : own) - k) * part;
	k /= own;
	for (i = 0; i < WIDE; i++) /* cameras that are gone leave theirs behind */
		if (m->wide[i].view == r)
			m->wide[i].cam = 0;
	for (i = 0; i < WIDE - 1 && m->wide[i].cam; i++)
		;
	m->wide[i].cam = cam;
	m->wide[i].view = r;
	m->wide[i].was = a;
	a = 2 * __builtin_atan2f(__builtin_sinf(a / 2) * k, __builtin_cosf(a / 2));
	F(r, 0xd0) = a > 2.4f ? 2.4f : a;
	m->wide[i].mine = F(r, 0xd0);
	++*(unsigned short *)(r + 0x2c);
}

/* What the game keeps of a view, for when it goes from one camera to another, as
   at the door of a house, has the game's own number. With the wide one in it,
   that would be made wider again, and at the next door once more. */
float kept(u32 r)
{
	struct Mem *m = MEM;
	u32 i;
	for (i = 0; i < WIDE; i++)
		if (m->wide[i].cam && m->wide[i].view == r && F(r, 0xd0) == m->wide[i].mine)
			return m->wide[i].was;
	return F(r, 0xd0);
}

/* The keys, one that switches and one that is held in the original. The second
   one switches here, the first does nothing. 1: done here. In a fight, and with
   other cameras, the game decides. */
int toggle(u32 ctl)
{
	u32 cam = U(ctl, 0xc);
	return cam && walking(kindOf(cam - 0x2c));
}

//The pause that the game makes after one of its keys counts here too.
int hold(u32 ctl, u32 pad)
{
	struct Mem *m = MEM;
	u32 cam = U(ctl, 0xc);
	m->keys++;
	if (!cam)
		return 0;
	m->kind = kindOf(cam - 0x2c);
	if (fight(m->kind) || m->kind == 13)
		return 1; //see fightKey 
	if (!walking(m->kind))
		return 0;
	if (F(pad, 0x1e0) != -1)
		return 1;
	m->on = m->fresh = !m->on;
	m->way.asked = 1;
	F(pad, 0x1e0) = 0.25f;
	return 1;
}

//reveal hidden objects
int looking(u32 decides)
{
	struct Mem *m = MEM;
	return B(decides, 0x60) & 1 || (m->active && m->hidden && m->hidden == U(decides, 0x10));
}

// The action key while looking: 0 as always, 1 the game's own view, 2 something was revealed
int act(u32 decides, u32 pad)
{
	u32 hero = U(decides, 0x10), a, c, d;
	if (B(decides, 0x60) & 1)
		return 1;
	if (!looking(decides) || U(pad, 0x8c) != 1 || !(a = U(hero, 0xf0)))
		return 0;
	__asm__ volatile("call *%3" : "+a"(a), "=c"(c), "=d"(d) : "D"(table[REVEAL]) : GAME);
	return a & 255 ? 2 : 0;
}
