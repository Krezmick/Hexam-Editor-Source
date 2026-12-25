/* Broken barrels, crates and pots stay. Breaking is a clip in which the pieces
   fly apart and then go: they shrink away or sink. This looks through a clip
   once, when a thing breaks, for where that begins. From there on the pieces
   keep the size, and where they sink the place, that they had. Their materials
   fade as well; these stay as they were before that.
   At the end of the clip the game removes the whole thing. Shortly before that
   the clip is stopped and the game does what it always does at the end, but for
   the removal. The area takes it along when the player leaves. */
typedef unsigned U; typedef unsigned short H; typedef unsigned char C;
typedef struct { H clip, flags; float speed, at, time, was; U more; } Slot;   /* one playing clip */
typedef struct { float move[4], size[4], turn[4]; } Pose;
#define GAME "memory", "cc", "st", "st(1)", "st(2)", "st(3)", "st(4)", "st(5)", "st(6)", "st(7)"
#define STEPS 64
#define NODES 160
#define SLOTS 8
typedef struct { U *obj; float *clip; float len, size, move, fade; } Clip;
typedef struct { float len, size, move, fade; U nodes; char shown[STEPS + 4], moving[STEPS + 4]; } Note; /* for the log */
struct { U n; Note note[16]; U broke, kept; } notes;
static U *keep; /* the thing that is not to be removed now */
static Clip clips[64]; static U next;
static Pose pose[NODES] __attribute__((aligned(16))), last[NODES] __attribute__((aligned(16)));
static float top[NODES];
extern U table[16];
#define finish ((void (__stdcall *)(U *))table[4]) /* what the game does when the clip has ended */
#define sample ((void (__stdcall *)(U *, Slot *, Pose *))table[0])
#define __stdcall __attribute__((stdcall))
#define P(p, o) (*(U **)((C *)(p) + (o)))
static float mag(float x) { return x < 0 ? -x : x; }
static float big(const float *v) { float a = mag(v[0]), b = mag(v[1]), c = mag(v[2]); a = a > b ? a : b; return a > c ? a : c; }
static float *clipof(U *obj, Slot *s) { return (float *)P(P(obj, 0x20), s->clip * 28); }

static void at(U *obj, Slot *s, float t, Pose *to)
{
	Slot copy[SLOTS]; U n = P(obj, 0x1c)[3], i;
	for (i = 0; i < n; i++) { copy[i] = s[i]; copy[i].time = t; }
	sample(obj, copy, to);
}

static Clip *known(U *obj, Slot *s)
{
	float *c = clipof(obj, s); U i;
	for (i = 0; i < 64; i++) if (clips[i].clip == c && clips[i].obj == obj && clips[i].len == c[1]) return clips + i;
	return 0;
}

/* Where the materials begin to change after the pieces have flown, or a time
   that does not come. A clip has a list of what changes: a curve each, of which
   those with one number or a colour can be transparency. */
static float fades(U *obj, Slot *s, int from)
{
	U *clip = P(obj, 0x20), *desc, *list, *bank, n, i; float len, first = 1e30f, was, v[4]; int k;
	clip += s->clip * 7; desc = P(clip, 0); list = P(clip, 0x14); len = *(float *)(desc + 1);
	n = desc[6];
	if (!n || n > 256 || !list || !(bank = P(obj, 0x78)) || !(bank = (U *)bank[desc[7]]) || !(bank = P(bank, 0xc))) return first;
	for (i = 0; i < n; i++) {
		U *curve = (U *)bank[list[2 * i]]; int c;
		if (!curve || ((c = *curve == table[7] ? 0 : 3) && *curve != table[8])) continue;
		for (was = 0, k = from; k <= STEPS; k++) {
			float t = k < STEPS ? len * k / STEPS : len * .9995f; U a, x = (U)curve, d;
			__asm__ volatile("push %4\n\tpush %3\n\tcall *%5" : "=a"(a), "+c"(x), "=d"(d) : "r"(*(U *)&t), "r"(v), "S"(P(P(curve, 0), 4)) : GAME);
			if (k == from) was = v[c];
			else if (mag(v[c] - was) > .02f) { t = len * (k - 1) / STEPS; if (t < first) first = t; break; }
		}
	}
	return first;
}

static void measure(U *obj, Slot *s)
{
	float *c = clipof(obj, s), len = c[1], went[STEPS + 1], far = 0, x, y, z; int shown[STEPS + 1], most = 0, k, j, peak = 0;
	U *info = P(obj, 0x1c), n = info[1], i; Clip *me = clips + next++ % 64;
	me->obj = obj; me->clip = c; me->len = len; me->size = me->move = len * 2; me->fade = 1e30f;
	if (!n || n > NODES || !info[3] || info[3] > SLOTS || !(len > .05f)) return;
	for (i = 0; i < n; i++) top[i] = 0;
	for (k = 0; k <= STEPS; k++) {
		at(obj, s, k < STEPS ? len * k / STEPS : len * .9995f, pose);
		went[k] = 0;
		for (i = 0; i < n; i++) {
			if ((x = big(pose[i].size)) > top[i]) top[i] = x;
			if (k) { x = pose[i].move[0] - last[i].move[0]; y = pose[i].move[1] - last[i].move[1]; z = pose[i].move[2] - last[i].move[2]; went[k] += mag(x) + mag(y) + mag(z); }
			last[i] = pose[i];
		}
	}

	for (j = 0; j < 3; j++) {
		for (y = 0, k = 1; k <= STEPS; k++) if (went[k] > y && (!j || went[k] < far)) y = went[k];
		if (y > 0) far = y;
	}
	for (k = 1; k <= STEPS && went[k] < far; k++);
	peak = k;
	for (k = 0; k <= STEPS; k++) {
		at(obj, s, k < STEPS ? len * k / STEPS : len * .9995f, pose);
		for (shown[k] = 0, i = 0; i < n; i++) shown[k] += top[i] > .01f && big(pose[i].size) >= top[i] * .95f;
		if (shown[k] > most) most = shown[k];
	}
	for (k = STEPS; k > 0 && shown[k] * 10 < most * 9; k--);
	if (k < STEPS && k > 0) me->size = len * k / STEPS;
	//lying still, and then moving again: that is sinking away
	for (k = peak + 1; k < STEPS && !(went[k] < far * .03f && went[k + 1] < far * .03f); k++);
	for (j = k; j <= STEPS && went[j] < far * .03f; j++);
	if (far > 0 && k < STEPS && j <= STEPS) me->move = len * (j - 1) / STEPS;
	me->fade = fades(obj, s, peak + 1 < STEPS ? peak + 1 : STEPS - 1);
	if (notes.n < 16) {
		Note *o = notes.note + notes.n;
		o->len = len; o->size = me->size; o->move = me->move; o->fade = me->fade < len ? me->fade : len * 2; o->nodes = n;
		for (k = 0; k <= STEPS; k++) {
			o->shown[k] = '0' + (most ? shown[k] * 9 / most : 0);
			o->moving[k] = '0' + (far > 0 ? (int)(went[k] / far * 8.99f + (went[k] > far * .001f)) : 0);
			if (o->moving[k] > '9') o->moving[k] = '9';
		}
		notes.n++;
	}
}

/* every frame, for each animated thing in the game */
int seen(C *part)
{
	U *thing = P(part, 0x10), *p, *clips, *decides, *health, i; C *state; Slot *s; float len;
	if (!thing || *thing != table[1] || !(state = (C *)P(part, 0xf8)) || (U)(state[2] - 0x17) > 3 || state[10]) return 0;
	if (!(p = P(thing, 0x44)) || !(p = P(p, 0xb4)) || !(p = P(p, 0x10)) || !P(p, 8) || !(clips = P(p, 0x98)) || !*clips) return 0;
	s = (Slot *)*clips; p = P(p, 8);
	if (!known(p, s)) { notes.broke++; measure(p, s); }
	decides = P(thing, 0x90); health = P(thing, 0xa4);
	if (!decides || !health) return 0;
	if (!(decides[20] & 0x8000)) {
		len = clipof(p, s)[1];
		if (s->at < len * .5f || (s->at < len * .98f && s->at + s->speed * .3f < len)) return 0;
		if (!(((C *)health)[0x72] & 0x20)) return 0; /* it stays in the original as well */
		keep = thing;
		finish(health);
		keep = 0;
		if (!(decides[20] & 0x8000)) return 0;
	}
	for (i = 0; i < P(p, 0x1c)[3]; i++) s[i].speed = 0;
	return 1;
}

/* In place of the removal. 1: not removed. A reference is the thing, the next
   and the previous one; the first is noted in the thing. Those that are part of
   the thing itself stay. */
int stays(U *part)
{
	U *thing = part ? part - 11 : 0, *r, *next, *n, *b;
	if (!thing || thing != keep) return 0;
	for (r = P(thing, 4); r; r = next) {
		next = P(r, 8);
		if (r >= thing && r < thing + 0x9e0 / 4) continue;
		n = P(r, 4); b = P(r, 8);
		if (P(thing, 4) == r) thing[1] = (U)b;
		if (n) n[2] = (U)b;
		if (b) b[1] = (U)n;
		r[0] = r[1] = r[2] = 0;
	}
	if ((r = P(thing, 0x60)) && !(r[11] >> 27 & 1)) r[11] &= ~4u;
	notes.kept++;
	return 1;
}

/* in place of the game's reading of a clip */
void __stdcall pieces(U *obj, Slot *s, Pose *to)
{
	Clip *c = known(obj, s); float t = s->time; U i, n;
	if (c && t == c->fade && s->at > t) t = s->at < c->len ? s->at : c->len * .9995f; // set below
	if (!c || (t <= c->move && t == s->time)) sample(obj, s, to);
	else if (t <= c->move) at(obj, s, t, to);
	else at(obj, s, c->move, to);
	if (c && t > c->size) {
		at(obj, s, c->size, pose);
		for (n = P(obj, 0x1c)[1], i = 0; i < n; i++) { to[i].size[0] = pose[i].size[0]; to[i].size[1] = pose[i].size[1]; to[i].size[2] = pose[i].size[2]; }
	}
	if (c && t > c->fade) /* the materials come after this, and ask for the time again */
		for (n = P(obj, 0x1c)[3], i = 0; i < n; i++) s[i].time = c->fade;
}
