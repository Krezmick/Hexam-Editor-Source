"""Runs d3d9.dll itself in an emulated processor, with a made-up Windows and a
made-up Direct3D that keeps count of everything. No game files are needed; with
SUDEKI_EXE set, the texture loader of the game is run on top of it.

  mkdir /tmp/rt; RUNTIME_OUT=/tmp/rt go test -run ExportRuntime .
  python3 runtime/test.py /tmp/rt        (needs: pip install unicorn pefile)
The words depth, depth water and debug after the folder run the other two parts."""
named = []
import sys, os, struct, pefile
from unicorn import *
from unicorn.x86_const import *
ROOT = sys.argv[1]; DEPTH = 'depth' in sys.argv; DEBUG = 'debug' in sys.argv; WATER = 'water' in sys.argv; OVER = 'over' in sys.argv; SHINE = 'shine' in sys.argv; HUD = 'hud' in sys.argv; LIFE = 'life' in sys.argv; PLACE = 'place' in sys.argv; WIDE = 'wide' in sys.argv; HERE = os.path.dirname(os.path.abspath(__file__))
P = lambda *a: struct.pack('<%dI' % len(a), *[x & 0xffffffff for x in a])
DXT1, DXT4, DXT5 = 0x31545844, 0x34545844, 0x35545844 # the game has DXT4 for what is DXT5 in its files, see 0x6c1258

class Box:
    def __init__(s):
        s.mu = mu = Uc(UC_ARCH_X86, UC_MODE_32)
        mu.mem_map(0x10000000, 0x100000); mu.mem_map(0x20000000, 0xc000000); s.heap = 0x20000000
        mu.mem_map(0x30000000, 0x8000000); mu.mem_write(0x30000000, b'\xc3' * 0x8000000); s.stub = 0x30000100
        s.fn = {}; mu.hook_add(UC_HOOK_CODE, s.on, begin=0x30000100, end=0x37ffffff)
        mu.hook_add(UC_HOOK_MEM_INVALID, s.bad)
        s.depth = 0
    def bad(s, mu, kind, a, n, v, _): print('BAD ACCESS at %x of %x' % (mu.reg_read(UC_X86_REG_EIP), a)); return False
    def alloc(s, n):
        b = b'\0' * n if isinstance(n, int) else n
        a = s.heap; s.heap += len(b) + 47 & ~31; s.mu.mem_write(a, b); return a
    def u(s, a): return struct.unpack('<I', s.mu.mem_read(a, 4))[0]
    def rd(s, a, n): return bytes(s.mu.mem_read(a, n))
    def text(s, a): b = s.rd(a, 200) if 0x20000000 <= a and a + 3000 > 0x2c000000 and a < 0x2c000000 else s.rd(a, 3000 if a >= 0x50000000 else 2000); return b[:b.index(0)].decode('latin1')
    def arg(s, i): return s.u(s.mu.reg_read(UC_X86_REG_ESP) + 4 + 4 * i)
    def make(s, f, pop, name=''): a = s.stub; s.stub += 16; s.fn[a] = (f, pop, name); return a
    def on(s, mu, a, n, _):
        if a not in s.fn: return
        f, pop, name = s.fn[a]; esp = mu.reg_read(UC_X86_REG_ESP); ret = s.u(esp); r = f(*[s.arg(i) for i in range(pop // 4)]) if pop >= 0 else f()
        mu.reg_write(UC_X86_REG_EAX, (r or 0) & 0xffffffff); mu.reg_write(UC_X86_REG_ESP, esp + 4 + max(pop, 0)); mu.reg_write(UC_X86_REG_EIP, ret)
    def call(s, f, *args, eax=None, stdcall=True):
        mu = s.mu; esp = 0x100f0000
        for a in reversed(args): esp -= 4; mu.mem_write(esp, P(a))
        want = esp + (4 * len(args) if stdcall else 0)
        esp -= 4; mu.mem_write(esp, P(0x30000000)); mu.reg_write(UC_X86_REG_ESP, esp)
        keep = [0x11111111, 0x22222222, 0x33333333, 0x44444444]; regs = [UC_X86_REG_EBX, UC_X86_REG_ESI, UC_X86_REG_EDI, UC_X86_REG_EBP]
        for r, v in zip(regs, keep): mu.reg_write(r, v)
        if eax is not None: mu.reg_write(UC_X86_REG_EAX, eax)
        mu.emu_start(f, 0x30000000)
        if stdcall:
            assert mu.reg_read(UC_X86_REG_ESP) == want, 'stack is off by %d' % (mu.reg_read(UC_X86_REG_ESP) - want)
            assert [mu.reg_read(r) for r in regs] == keep, 'a register was not kept'
        return mu.reg_read(UC_X86_REG_EAX)
    def method(s, obj, n, *args): return s.call(s.u(s.u(obj) + 4 * n), obj, *args)

b = Box(); mu = b.mu
# ------------------------------------------------------------------ Windows
files, clock, key, keys = {}, [1000], [0], {}
base = 'C:\\Games\\Sudeki\\'
def host(p):
    assert p.lower().startswith((base + 'SudekiMods\\runtime\\').lower()), 'it opened ' + p
    return os.path.join(ROOT, 'runtime', *p[len(base) + 19:].split('\\'))
def createFile(p, acc, share, sec, how, *_):
    try: f = open(host(b.text(p)), 'wb' if acc & 0x40000000 else 'rb')
    except FileNotFoundError: return -1
    files[len(files) + 100] = f; return len(files) + 99
def readFile(h, p, n, got, _): d = files[h].read(n); mu.mem_write(p, d); mu.mem_write(got, P(len(d))); return 1
def writeFile(h, p, n, got, _): files[h].write(b.rd(p, n)); files[h].flush(); mu.mem_write(got, P(n)); return 1
def attrs(p, _, out):
    try: t = os.stat(host(b.text(p))).st_mtime_ns // 100
    except FileNotFoundError: return 0
    mu.mem_write(out, P(0, 0, 0, 0, 0, t & 0xffffffff, t >> 32, 0, 0)); return 1
def put(p, s): mu.mem_write(p, s.encode('latin1') + b'\0')
def fmt(out, f, args):
    import re
    i = [0]
    def one(m):
        v = args(i[0]); i[0] += 1
        return b.text(v) if m[2] == 's' else format(v, m[1] + m[2]) if m[2] == 'x' else format(v - (v >> 31 << 32 if m[2] == 'd' else 0), m[1] + 'd')
    s = re.sub(r'%(\d*)([sxud])', one, b.text(f))[:1023]; put(out, s); return len(s)
def copyn(d, s, n): put(d, b.text(s)[:n - 1]); return d
import builtins
game = {}  # what the program would export
def readmem(p, a, out, n, got):
    try: d = mu.mem_read(a, n)
    except UcError: return 0
    mu.mem_write(out, bytes(d)); mu.mem_write(got, P(n)); return 1
loaded = [(0x400000, 0x300000, 'Sudeki.exe'), (0x50000000, 0x20000, 'd3d9.dll')]
def mod(i, p): a, n, t = loaded[i]; mu.mem_write(p + 20, P(a, n, a)); mu.mem_write(p + 32, t.encode() + b'\0'); return 1
walk = [0]
def nextmod(h, p): walk[0] += 1; return mod(walk[0], p) if walk[0] < len(loaded) else 0
def firstmod(h, p): walk[0] = 0; return mod(0, p)
hook = [0]
def setfilter(f): old = hook[0]; hook[0] = f; return old
def memstat(p): mu.mem_write(p, P(32, 50, 0, 0, 0, 0, 2047 << 20, 90 << 20))
def compare(a, b_): x, y = b.text(a), b.text(b_); return (x > y) - (x < y)
K = {'CreateToolhelp32Snapshot': (lambda f, p: files.setdefault(len(files) + 100, open(os.devnull)) and len(files) + 99, 8), 'GetCurrentProcess': (lambda: -1, 0), 'GetLocalTime': (lambda p: mu.mem_write(p, struct.pack('<8H', 2026, 12, 3, 23, 3, 40, 12, 0)), 4),
     'GetModuleHandleA': (lambda n: 0x400000, 4), 'GlobalMemoryStatus': (memstat, 4), 'Module32First': (firstmod, 8), 'Module32Next': (nextmod, 8), 'ReadProcessMemory': (readmem, 20), 'SetUnhandledExceptionFilter': (setfilter, 4), 'lstrcmpA': (compare, 8), 'lstrcmpiA': (lambda a, c: (lambda x, y: (x > y) - (x < y))(b.text(a).lower(), b.text(c).lower()), 8),
     'QueryPerformanceFrequency': (lambda p: mu.mem_write(p, struct.pack('<q', 10000000)) or 1, 4), 'QueryPerformanceCounter': (lambda p: (b.__dict__.__setitem__('ticks', getattr(b, 'ticks', 0) + getattr(b, 'step', 9000)), mu.mem_write(p, struct.pack('<q', b.ticks)), 1)[2], 4),
     'CloseHandle': (lambda h: files[h].close(), 4), 'CreateFileA': (createFile, 28), 'DisableThreadLibraryCalls': (lambda h: 1, 4), 'EnterCriticalSection': (lambda c: b.__dict__.__setitem__('depth', b.depth + 1), 4),
     'LeaveCriticalSection': (lambda c: b.__dict__.__setitem__('depth', b.depth - 1), 4), 'InitializeCriticalSection': (lambda c: 0, 4), 'GetCurrentProcessId': (lambda: 7, 0), 'GetFileAttributesExA': (attrs, 12),
     'GetFileSize': (lambda h, _: os.fstat(files[h].fileno()).st_size, 8), 'GetModuleFileNameA': (lambda h, p, n: (put(p, base + 'd3d9.dll'), len(base) + 8)[1], 12), 'GetProcessHeap': (lambda: 1, 0),
     'GetSystemDirectoryA': (lambda p, n: (put(p, 'C:\\Windows\\system32'), 19)[1], 8), 'GetTickCount': (lambda: clock[0], 0), 'HeapAlloc': (lambda h, f, n: b.alloc(n), 12), 'HeapFree': (lambda h, f, p: 1, 12),
     'LoadLibraryA': (lambda p: {'C:\\Windows\\system32\\d3d9.dll': 0x500, 'd3dx9_30.dll': 0x600}[b.text(p)], 4), 'GetProcAddress': (lambda m, n: (named.append(n), game.get(b.text(n), 0))[1] if m == 0x400000 else real[b.text(n)], 8), 'ReadFile': (readFile, 20), 'WriteFile': (writeFile, 20),
     'lstrcatA': (lambda d, s: (put(d, b.text(d) + b.text(s)), d)[1], 8), 'lstrcpynA': (copyn, 12), 'lstrlenA': (lambda p: len(b.text(p)), 4),
     'GetAsyncKeyState': (lambda k: 0x8000 * (key[0] if k == 0x78 else keys.get(k, 0)), 4), 'GetForegroundWindow': (lambda: 9, 0), 'GetWindowThreadProcessId': (lambda w, p: mu.mem_write(p, P(7)), 8),
     'wsprintfA': (lambda: fmt(b.arg(0), b.arg(1), lambda i: b.arg(2 + i)), -1), 'wvsprintfA': (lambda o, f, a: fmt(o, f, lambda i: b.u(a + 4 * i)), 12)}
pe = pefile.PE(os.path.join(HERE, 'd3d9.dll')); at = 0x50000000  # not where it wants to be
pe.relocate_image(at); im = bytes(pe.get_memory_mapped_image()); mu.mem_map(at, len(im) + 0x200000 & ~0xfff); mu.mem_write(at, im)
for d in pe.DIRECTORY_ENTRY_IMPORT:
    for i in d.imports: f, pop = K[i.name.decode()]; mu.mem_write(i.address - pe.OPTIONAL_HEADER.ImageBase + at, P(b.make(f, pop, i.name.decode())))
exp = {e.name.decode(): e.address + at for e in pe.DIRECTORY_ENTRY_EXPORT.symbols}

# ----------------------------------------------------------------- Direct3D
class Obj:
    live = {}
    def __init__(s, n, kind, own):
        s.refs, s.kind, s.priv = 1, kind, None
        def rel(p):
            s.refs -= 1; assert s.refs >= 0, 'released too often: ' + kind
            if not s.refs:
                del Obj.live[s.p]
                if s.priv: Obj.live[s.priv].rel()
            return s.refs
        s.rel = lambda: rel(0)
        def add(p): s.refs += 1; return s.refs
        def none(i): return lambda: (_ for _ in ()).throw(AssertionError('%s method %d was called' % (kind, i)))
        v = [b.make(none(i), -1) for i in range(n)]; v[1] = b.make(add, 4); v[2] = b.make(rel, 4)
        for i, (f, pop) in own.items(): v[i] = b.make(f, pop, kind + str(i))
        s.p = b.alloc(P(b.alloc(P(*v)))); Obj.live[s.p] = s; s.v = v
def rows(f, w, h): return ((w + 3) // 4 * (8 if f == DXT1 else 16), (h + 3) // 4) if f > 255 else (w * 4, h)
pad = [64]  # bytes behind each row
def texture(w, h, l, use, f, pool):
    if not l: l = max(w, h).bit_length()
    lev = []
    for i in range(l):
        by, ro = rows(f, max(1, w >> i), max(1, h >> i)); pitch = by + pad[0]
        lev.append((b.alloc(pitch * ro), pitch, by, ro, max(1, w >> i), max(1, h >> i)))
    def desc(p, i, out): mu.mem_write(out, P(f, 3, use, pool, 0, 0, *lev[i][4:])); return 0
    def lock(p, i, out, r, fl): assert pool == 1; t.locked += 1; mu.mem_write(out, P(lev[i][1], lev[i][0])); return 0
    def unlock(p, i): t.locked -= 1; return 0
    def priv(p, g, d, n, fl): assert n == 4 and fl == 1; t.priv = d; Obj.live[d].refs += 1; return 0
    def surf(p, i, out):
        def sdesc(p, out): mu.mem_write(out, P(f, 1, use, pool, 0, 0, *lev[i][4:])); return 0
        def slock(p, out, r, fl): mu.mem_write(out, P(lev[i][1], lev[i][0])); return 0
        mu.mem_write(out, P(Obj(17, 'surface', {12: (sdesc, 8), 13: (slock, 16), 14: (lambda p: 0, 4)}).p)); return 0
    t = Obj(22, 'texture %dx%d' % (w, h), {4: (priv, 20), 10: (lambda p: 3, 4), 13: (lambda p: l, 4), 17: (desc, 12), 18: (surf, 12), 19: (lock, 20), 20: (unlock, 8)})
    t.locked, t.lev, t.w, t.h, t.f, t.pool = 0, lev, w, h, f, pool
    return t
pixels = lambda t, i: b''.join(b.rd(t.lev[i][0] + y * t.lev[i][1], t.lev[i][2]) for y in range(t.lev[i][3]))
log, bound, dev = [], {}, {}
view, states, zw, gs = {}, {}, [], {}
now = {}  # what the device is set to
tells_ = {'pics': [0], 'asked': [0], 'lk': [], 'found': [[0.] * 20], 'last': -1}
def device():
    screen = [640, 480]
    def back(p, a, i, k, out):
        def sdesc(p, o): mu.mem_write(o, P(22, 1, 1, 0, 0, 0, *screen)); return 0
        if 'back' not in now: now['back'] = Obj(17, 'back buffer', {12: (sdesc, 8)}); now['back'].refs = 2
        else: now['back'].refs += 1
        mu.mem_write(out, P(now['back'].p)); return 0
    def create(p, w, h, l, u, f, pool, out, x): mu.mem_write(out, P(texture(w, h, l, u, f, pool).p)); return 0
    def rt(p, i, out):
        if i: return -1
        t = Obj.live[now.get('rt', target.p)]; mu.mem_write(out, P(t.p)); t.refs += 1; return 0
    def depth(p, out): t = Obj.live[now.get('ds') or zbuf.p]; mu.mem_write(out, P(t.p)); t.refs += 1; return 0
    def setrt(p, i, t):
        if not i: assert t in Obj.live; now['rt'] = t
        log.append(('target', i, t)); return 0
    def setds(p, t): assert not t or t in Obj.live; now['ds'] = t; return 0
    def mkquery(p, k, out):
        assert k == 9; q = {'n': 0, 'wait': 0}
        def issue(p, f):
            if f == 2: tells_['on'] = q; return 0
            assert f == 1 and tells_.pop('on') is q; k_ = struct.unpack('<4f', gs['const'][48:64]); assert k_[2] == 128 and log[-1][0] == 'draw' and log[-1][1] == bound.get(0)
            q['at'] = int(k_[0] * 5) * 4 + int(k_[1]); q['wait'] = 2; q['pic'] = tells_['pics'][0]
            if tells_['last'] != q['pic']: tells_['asked'][0] += 1; tells_['last'] = q['pic']
            return 0
        def data(p, out_, n, f): # the graphics card is still busy twice before the result is there
            tells_['lk'].append((f, tells_['pics'][0] - q['pic'])); q['wait'] -= 1
            if q['wait'] >= 0: return 1
            v = max(0, min(1, tells_['found'][0][q['at']])); mu.mem_write(out_, P(round(math.sqrt(v) * 16384))); return 0
        mu.mem_write(out, P(Obj(8, 'query', {6: (issue, 8), 7: (data, 16)}).p)); return 0
    def mkds(p, w, h, f, m, q, dis, out, x): made.append((f, m)); mu.mem_write(out, P(Obj(17, 'plain depth', {}).p)); return 0
    def game(*a):
        if gs.get(('ps',), (0,))[0] in dev.get('watched', ()): log.append(('own', gs[('ps',)][0], gs.get(('vs',), (0,))[0], [gs['tex', i] for i in range(4)], struct.unpack('<32f', gs.get('const', b'\0' * 512)[:128]), states.get(27, 0), (states.get(19), states.get(20), states.get(14, 0), states.get(195, 0)))); return 0
        if now.get('rt') in (None, now.get('back') and now['back'].p, target.p): log.append('game')
        else: log.append(('mask', now['rt'], dict(view), dict(states), gs.get(('vs',), (0,))[0], gs.get(('ps',), (0,))[0]))
        zw.append(states.get(14, 0)); return 0
    def setview(p, v):
        if v != 0x1234: view['v'] = struct.unpack('<4I2f', b.rd(v, 24))
        return 0
    def getview(p, v): mu.mem_write(v, struct.pack('<4I2f', *view.get('v', (0, 0, *screen, 0., 1.)))); return 0
    def setrs(p, k, v): states[k] = v; return 0
    def getrs(p, k, v): mu.mem_write(v, P(states.get(k, 0))); return 0
    def clear(p, n, r, what, c, z, st): log.append(('clear', what)); return 0
    # Everything the game may have set. State blocks and the index buffer (59, 102 to 105) are not to be touched.
    for i in range(5): gs['tex', i] = 0
    def setter(name, n, pop):
        def f(p, *a): gs[(name,) + a[:n]] = a[n:]; return 0
        return f, pop
    def getobj(name):
        def f(p, *a):
            o = gs.get((name,) + a[:-1], (0,)); o = o if isinstance(o, int) else o[0]
            if o in Obj.live: Obj.live[o].refs += 1
            else: o = 0  # a real device keeps what is set alive
            mu.mem_write(a[-1], P(o)); return 0
        return f
    def getss(p, s, k, v): mu.mem_write(v, P(gs.get(('ss', s, k), (0,))[0])); return 0
    def setfvf(p, f): gs['fvf',] = (f,); gs['decl',] = (0,); return 0
    def setdecl(p, x): gs['decl',] = (x,); return 0 # and as in Windows, the format is not forgotten
    def getfvf(p, v): mu.mem_write(v, P(gs.get(('fvf',), (0,))[0])); return 0
    def getstream(p, i, v, o, st): assert not i; x = gs.get(('stream', 0), (0, 0, 0)); mu.mem_write(v, P(x[0])); mu.mem_write(o, P(x[1])); mu.mem_write(st, P(x[2])); Obj.live[x[0]].__dict__.__setitem__('refs', Obj.live[x[0]].refs + 1) if x[0] else 0; return 0
    def getconst(p, r, c, n): mu.mem_write(c, gs.get('const', b'\0' * 512)[16 * r:16 * (r + n)]); return 0
    def getcut(p, v): mu.mem_write(v, gs.get('cut', bytes(16))); return 0
    def setcut(p, v): gs['cut'] = b.rd(v, 16); return 0
    def shader(kind):
        def f(p, code, out):
            assert b.u(code) in (code_mark, 0xfffe0101, 0xffff0101); n = 0
            while b.u(code) != code_mark and b.u(code + 4 * n) != 0xffff: n += 1
            text = b.rd(code, 4 * n + 4)
            def back(p, out, size): (mu.mem_write(out, text) if out else 0); mu.mem_write(size, P(len(text))); return 0
            o = Obj(5, kind, {4: (back, 12)}); o.text = text; mu.mem_write(out, P(o.p)); return 0
        return f
    def settex(p, s, t): bound[s] = t; gs['tex', s] = t; return 0
    def quad(p, k, n, q, stride):
        v = struct.unpack('<24f', b.rd(q, 96)); log.append(('draw', bound.get(0), k, n, stride, v, now.get('rt'), dict(bound), now.get('ds'), (states.get(7), states.get(14), states.get(23)), view.get('v'))); gs['stream', 0] = (0, 0, 0); return 0
    def vconst(p, r, c, n): mu.mem_write(c, b''.join(struct.pack('<4f', *gs.get(('vs number', r + i), (r + i, .1, .2, .3))) for i in range(n))); return 0
    def constf(p, r, c, n): k = gs.get('const', b'\0' * 512); gs['const'] = k[:16 * r] + b.rd(c, 16 * n) + k[16 * (r + n):]; log.append(('size', struct.unpack('<%df' % (4 * n), b.rd(c, 16 * n)))); return 0
    def reset(p, pp):
        left = [o.kind for o in Obj.live.values() if o.kind == 'surface' or getattr(o, 'pool', 1) == 0 or o.kind == 'back buffer' and o.refs > 1]
        log.append(('reset', left)); screen[:] = [800, 600]; return 0
    ok = lambda n: (lambda *a: 0, n)
    target, zbuf = Obj(17, 'target', {}), Obj(17, 'depth', {})
    d = Obj(119, 'device', {3: ok(4), 16: (reset, 8), 17: (lambda *a: log.append('present'), 20), 18: (back, 20), 23: (create, 36), 34: (lambda *a: log.append('copy'), 24), 29: (mkds, 36), 118: (mkquery, 12), 37: (setrt, 12), 38: (rt, 12),
        39: (setds, 8), 40: (depth, 8), 41: ok(4), 42: ok(4), 43: (clear, 28), 81: (game, 16), 82: (game, 28), 87: (setdecl, 8), 88: (getobj('decl'), 8), 95: (vconst, 16), 90: (getfvf, 8), 93: (getobj('vs'), 8), 108: (getobj('ps'), 8), 64: (getobj('tex'), 12), 68: (getss, 16), 100: setter('stream', 1, 20), 101: (getstream, 20), 110: (getconst, 16), 94: ok(16), 47: (setview, 8), 48: (getview, 8), 57: (setrs, 12), 58: (getrs, 12), 75: (setcut, 8), 76: (getcut, 8), 65: (settex, 12), 69: setter('ss', 2, 16), 83: (quad, 20), 89: (setfvf, 8), 91: (shader('vertex shader'), 12), 92: setter('vs', 0, 8),
        106: (shader('pixel shader'), 12), 107: setter('ps', 0, 8), 109: (constf, 16)})
    global constf_; constf_ = constf; d.target, d.zbuf = target, zbuf
    return d
code_mark, made = 0xffff0300, []
def compile_(src, n, _d, _i, fn, prof, fl, out, err, tab):
    s = b.rd(src, n).decode(); assert b.text(fn) in ('main', 'first'); compiled.append((b.text(prof), s))
    def blob(d): a = b.alloc(d); return Obj(5, 'blob', {3: (lambda p: a, 4), 4: (lambda p: len(d), 4)}).p
    if 'BROKEN' in s: mu.mem_write(err, P(blob(b'(2): error X3000: syntax error\0'))); return 0x80004005
    mu.mem_write(out, P(blob(P(code_mark)))); return 0
compiled = []
def d3dcreate(v):
    def mkdev(p, a, t, w, f, pp, out): dev['o'] = device(); mu.mem_write(out, P(dev['o'].p)); return 0
    dev['d3d'] = Obj(17, 'd3d', {4: (lambda p: 3, 4), 11: (lambda *a: 0, 28), 16: (mkdev, 28)}); return dev['d3d'].p
real = {'Direct3DCreate9': b.make(d3dcreate, 4), 'D3DXCompileShader': b.make(compile_, 40)}

# -------------------------------------------------------------------- tests
def check(name, ok):
    print(('ok    ' if ok else 'WRONG ') + name); check.bad += not ok
check.bad = 0
def keyof(px):  # as in d3d9.c, for 32-bit colours
    h1, h2 = 2166136261, 0
    for v in struct.unpack('<%dI' % (len(px) // 4), px):
        v |= 0xff000000; h1 = (h1 ^ v) * 16777619 & 0xffffffff; h2 = (h2 + v) * 2654435761 & 0xffffffff; h2 ^= h2 >> 15
    return h1, h2
SKY = {n: struct.pack('<16I', *[(n * 7919 + i) & 0xffffff for i in range(16)]) for n in (1, 2, 3, 4, 5, 6, 7, 8, 9)}
if DEPTH: open(os.path.join(ROOT, 'runtime', 'sky.idx'), 'wb').write(b'HXT1' + P(6) + b''.join(P(*keyof(SKY[n]), 4 | 4 << 16, n) for n in SKY if n < 7))
if DEPTH:  # three shaders: with depth and light and a first step, with depth, and an ordinary one
    for n in 'abcwm': open(os.path.join(ROOT, 'runtime', 'shaders', n + '.hlsl'), 'w').write(n)
    open(os.path.join(ROOT, 'runtime', 'effects.txt'), 'w').write('shaders\\c.hlsl\tPlain\nshaders\\a.hlsl\tRays\tdlf' + 'b5' * WIDE + '\nshaders\\b.hlsl\tShade\td\n' + ('shaders\\w.hlsl\tLake\tdlwo\n' if OVER else 'shaders\\w.hlsl\tLake\tdlw\n') * WATER + 'shaders\\m.hlsl\tArmour\tdfm\n' * SHINE)
hudfile = lambda t: open(os.path.join(ROOT, 'runtime', 'hud.txt'), 'w').write(t)
if HUD: os.path.exists(os.path.join(ROOT, 'runtime', 'effects.txt')) and os.remove(os.path.join(ROOT, 'runtime', 'effects.txt')); hudfile('80\r\n72\r\n0\r\n')
if LIFE:
    SKY[1] = struct.pack('<4I', *[0xff000000 | 7919 + i for i in range(4)]) # one block of DXT4
    open(os.path.join(ROOT, 'runtime', 'sky.idx'), 'wb').write(b'HXT1' + P(3) + b''.join(P(*keyof(SKY[n]), 4 | 4 << 16, k) for n, k in ((1, 7), (2, 0x201), (3, 0x101))))
    for n in 'xy': open(os.path.join(ROOT, 'runtime', 'shaders', n + '.hlsl'), 'w').write(n)
    WIND = '1000 1000 1000 700 40000'; BUG = '%d 9000 1100 3500 500 2400 %d 0 7000 620 -620 1050 350 1000'
    effects = lambda *l: open(os.path.join(ROOT, 'runtime', 'effects.txt'), 'w').write(''.join(l)); wind_ = 'shaders\\x.hlsl\tWind\tv\t%s\n' % WIND
    effects(wind_, 'shaders\\x.hlsl\tDay\ts\t%s\n' % (BUG % (14000, 1000)), 'shaders\\y.hlsl\tNight\ts\t%s\n' % (BUG % (12000, 2000)))
if DEBUG: open(os.path.join(ROOT, 'runtime', 'debug.txt'), 'w').write('on')
if SHINE and os.environ.get('DEBRIS_EXE'):
    g = pefile.PE(os.environ['DEBRIS_EXE']); im = bytes(g.get_memory_mapped_image()); mu.mem_map(0x400000, len(im) + 0x1fffff & ~0xfffff); mu.mem_write(0x400000, im)
b.call(at + pe.OPTIONAL_HEADER.AddressOfEntryPoint, at, 1, 0)
d3d = b.call(exp['Direct3DCreate9'], 32)
check('it gives a stand-in', d3d != dev['d3d'].p and b.method(d3d, 4) == 3)
out = b.alloc(4); b.method(d3d, 16, 0, 1, 9, 0x40, b.alloc(P(640, 480) + b'\0' * 56), out); D = b.u(out)
check('and one for the device', D != dev['o'].p)
def new(w, h, l, f, data):
    o = b.alloc(4); assert b.method(D, 23, w, h, l, 0, f, 1, o, 0) == 0; t = Obj.live[b.u(o)]
    p = 0
    for a, pitch, by, ro, *_ in t.lev:
        for y in range(ro): mu.mem_write(a + y * pitch, data[p:p + by]); p += by
    return t
if HUD: # the program, with a place for the notes of the camera code
    way = b.alloc(b'\0' * 512); mu.mem_map(0x400000, 0x2000); mu.mem_write(0x40003c, P(0x80)); mu.mem_write(0x400080, struct.pack('<IHHIIIHH', 0x4550, 0x14c, 1, 0, 0, 0, 0xe0, 0)); mu.mem_write(0x400080 + 24 + 0xe0, b'.hexam\0\0' + P(0x1000, 0x1000, 0, 0, 0, 0, 0, 0)); mu.mem_write(0x401000, P(way))
if HUD: # another size for the display in the game, and the key that hides it
    dv = dev['o']; vt_ = b.u(dv.p); con, seen_ = [None], []
    def own(i, f, pop): mu.mem_write(vt_ + 4 * i, P(b.make(f, pop, 'hud%d' % i)))
    def sc(p, r, c, n):
        if r <= 3 and r + n >= 7: con[0] = struct.unpack('<16f', b.rd(c + (3 - r) * 16, 64))
        return 0
    own(94, sc, 16)
    def drawn(*a): # where things end up: the matrix, unless their shader has no use for it, and then the part of the screen
        v = view.get('v', (0, 0, 640, 480, 0, 1)); sh = gs.get(('vs',), (0,))[0]; m = list(I_ if sh and sh == letters[0] else con[0]); drew.append((sh, v[:4])); who_.append(gs.get(('ps',), (0,))[0])
        assert v[0] + v[2] <= 640 and v[1] + v[3] <= 480
        m[:4] = [x * v[2] / 640 for x in m[:4]]; m[4:8] = [x * v[3] / 480 for x in m[4:8]]; m[3] += (2 * v[0] + v[2]) / 640 - 1; m[7] += 1 - (2 * v[1] + v[3]) / 480
        seen_.append((tuple(m), struct.unpack('<4i', gs.get('cut', bytes(16))) if states.get(174) else None)); return 0
    blend, who_ = [], []; own(109, lambda p, r, c, n: (blend.append(b.rd(c, 4)) if n == 1 and r == 0 else None, constf_(p, r, c, n))[1], 16)
    I_, letters, drew = [1., 0, 0, 0, 0, 1., 0, 0, 0, 0, 1., 0, 0, 0, 0, 1.], [0], []
    own(81, drawn, 16); own(82, drawn, 28); own(83, drawn, 20)
    locks_, usage_ = [], [0]
    def vbuf(data):
        a = b.alloc(data); return Obj(14, 'points', {11: (lambda p, o, n, out, f: (locks_.append(f), mu.mem_write(out, P(a)), 0)[2], 20), 12: (lambda p: 0, 4), 13: (lambda p, q: (mu.mem_write(q, P(100, 0, usage_[0], 0, len(data), 0)), 0)[1], 8)}).p
    o = b.alloc(4); b.method(D, 18, 0, 0, 0, o); back = b.u(o); b.method(back, 2); b.method(D, 37, 0, back)
    layer = b.alloc(b'\0' * 0x200); ui = b.alloc(b'\0' * 0x174 + P(layer) + b'\0' * 64); fader = b.alloc(b'\0' * 0x100); state = lambda v: mu.mem_write(layer + 0xb8, P(v)); state(1)
    game['?GetUIScene@@YAPAVCUIScene@@XZ'] = b.make(lambda: ui, 0); game['?GetScreenFader@@YAPAVCScreenFader@@XZ'] = b.make(lambda: fader, 0)
    flat = [2 / 640, 0, 0, -1, 0, -2 / 480, 0, 1, 0, 0, 1, 0, 0, 0, 0, 1]
    def matrix(m): b.method(D, 94, 3, b.alloc(struct.pack('<16f', *m)), 4)
    wipe, deep_ = [3], [60]
    def picture(*flats):
        b.method(D, 41); b.method(D, 43, 0, 0, wipe[0], 0, 0, 0)
        for i in range(deep_[0]): matrix([1, 0, 0, i, 0, 1, 0, 0, 0, 0, 1, -1, 0, 0, 1, 5 + i]); b.method(D, 82, 4, 0, 0, 9, 0, 3)
        matrix(flat); seen_.clear()
        for f in flats: f()
        r = list(seen_); b.method(D, 42); b.method(D, 17, 0, 0, 0, 0); return r
    big = lambda: b.method(D, 82, 4, 0, 0, 90, 0, 30)
    pts = lambda *q: b.alloc(b''.join(struct.pack('<5f', x, y, 0, 0, 0) for x, y in q))
    allover = lambda: b.method(D, 83, 5, 2, pts((0, 0), (640, 0), (0, 480), (640, 480)), 20); little = lambda: b.method(D, 83, 5, 2, pts((10, 10), (90, 10), (10, 60), (90, 60)), 20)
    for _ in range(3): picture(big)
    r = picture(big); check('a thing of the display is drawn for each part of the picture', len(r) == 7 and states.get(174) == 0)
    def on(m, x, y): return ((x * m[0] + m[3] + 1) * 320, (1 - (y * m[5] + m[7])) * 240)
    near = lambda a_, b_: all(abs(x - y) < .6 for x, y in zip(a_, b_))
    check('what is between stays where it is', all(near(on(m, 300, 200), (300, 200)) for m, c in r[:3]))
    want = [(8, 8), (632, 8), (8, 472), (632, 472)]; src = [(10, 10), (630, 10), (10, 470), (630, 470)]
    check('and shrinks towards its corner', all(near(on(m, *p), q) for (m, c), p, q in zip(r[3:], src, want)))
    ins = lambda c, x, y: c[0] <= x < c[2] and c[1] <= y < c[3]
    check('each part is cut to its place', all(ins(c, *q) for (m, c), q in zip(r[3:], want)) and [sum(ins(c, *q) for m, c in r) for q in want] == [1] * 4)
    check('no two parts of the original overlap, and nothing is lost', all(sum(ins(c, *on(m, x, y)) for m, c in r) == 1 for x in range(3, 640, 13) for y in range(3, 480, 11)))
    check('what comes with its points as well', len(picture(little)) == 7); check('a flash over everything is left alone', picture(allover) == [(tuple(struct.unpack('<16f', struct.pack('<16f', *flat))), None)])
    vb = vbuf(b.rd(pts((0, 0), (640, 0), (0, 480), (640, 480)), 80)); b.method(D, 100, 0, vb, 0, 20); check('also from a buffer', len(picture(lambda: b.method(D, 81, 5, 0, 2))) == 1); vb = vbuf(b.rd(pts((0, 0), (40, 0), (0, 80), (40, 80)), 80)); b.method(D, 100, 0, vb, 0, 20); check('and a small thing from one is not', len(picture(lambda: b.method(D, 81, 5, 0, 2))) == 7)
    # what a sign says: ends and a middle of their own, then the words, all from one buffer that is filled anew all the time; with it the heroes, in the same draw
    quads = lambda *q: b''.join(struct.pack('<5f', x, y, 0, 0, 0) for (x0, y0, x1, y1) in q for x, y in ((x0, y0), (x1, y0), (x0, y1), (x1, y0), (x1, y1), (x0, y1)))
    SIGN = [(150, 330, 170, 440), (170, 330, 470, 440), (470, 330, 490, 440)]; WORDS = [(160 + 12 * i, 360, 170 + 12 * i, 372) for i in range(26)]; HEROES = [(560, 400, 630, 470), (520, 450, 600, 460)]; MAP = [(10, 10, 90, 80)]
    def batch(q): d_ = quads(*q); v_ = vbuf(d_); n_ = 2 * len(q); return lambda: (b.method(D, 100, 0, v_, 0, 20), b.method(D, 81, 4, 0, n_), b.method(D, 100, 0, 0, 0, 0))
    usage_[0] = 0x200; one, words = batch(SIGN + HEROES + MAP), batch(WORDS); locks_.clear()
    for size in (50, 80, 125):
        hudfile('%d\r\n72\r\n0\r\n' % size); clock[0] += 1100; picture(one, words); picture(one, words); f_ = size / 100
        for name, things_ in (('the box', one), ('its words', words)):
            r = picture(one, words); n_ = len(r) // 2; r = r[:n_] if things_ is one else r[n_:]
            hits = lambda x, y: [on(m, x, y) for m, c in r if ins(c, *on(m, x, y))]
            for_ = [(155, 335), (168, 400), (171, 366), (245, 366), (300, 435), (334, 366), (420, 366), (466, 331), (488, 438)]; got = [hits(*q) for q in for_]
            check('a sign, %d%%: %s stays whole and where it is' % (size, name), all(len(g_) == 1 and near(g_[0], q) for g_, q in zip(got, for_)))
        r = picture(one, words); r = r[:len(r) // 2]; c_ = [(600, 460), (10, 10), (89, 79)]; got = [[on(m, x, y) for m, c in r if ins(c, *on(m, x, y))] for x, y in c_]; w_ = [(640 - (640 - 600) * f_, 480 - 20 * f_), (10 * f_, 10 * f_), (89 * f_, 79 * f_)]
        check('and what is in the corners has its size all the same, %d%%' % size, all(len(g_) == 1 and near(g_[0], q) for g_, q in zip(got, w_)))
        check('with nothing drawn twice', all(sum(ins(c, *on(m, x, y)) for m, c in r) <= 1 for x in range(3, 640, 13) for y in range(3, 480, 11)))
    check('the game never waits for this', set(locks_) == {0x1000}); usage_[0] = 0
    # a box of several tiles, and the map and the heroes, which reach over the borders with what cannot be seen of them
    usage_[0] = 0x200; TILES = [(150 + 34 * i, 330, 184 + 34 * i, 440) for i in range(10)]; tiles = batch(TILES)
    WIDE = [(5, 5, 330, 200), (10, 10, 90, 80), (300, 330, 635, 475), (330, 400, 640, 440), (560, 400, 630, 470)]; wide = batch(WIDE)
    for size in (50, 80, 125):
        hudfile('%d\r\n72\r\n0\r\n' % size); clock[0] += 1100; picture(tiles); picture(tiles); r = picture(tiles); f_ = size / 100
        got = [[on(m, x, y) for m, c in r if ins(c, *on(m, x, y))] for x, y in ((155, 335), (300, 366), (485, 436))]; check('a box of several tiles stays too, %d%%' % size, all(len(g_) == 1 and near(g_[0], q) for g_, q in zip(got, ((155, 335), (300, 366), (485, 436)))))
        picture(wide); picture(wide); r = picture(wide); c_ = [(600, 460), (10, 10), (89, 79)]; got = [[on(m, x, y) for m, c in r if ins(c, *on(m, x, y))] for x, y in c_]; w_ = [(640 - (640 - 600) * f_, 480 - 20 * f_), (10 * f_, 10 * f_), (89 * f_, 79 * f_)]
        check('the map and the heroes are not taken for one, %d%%' % size, len(r) == 7 and all(len(g_) == 1 and near(g_[0], q) for g_, q in zip(got, w_)))
    usage_[0] = 0; picture(big); picture(big)
    keys[72] = 1; picture(one); keys[72] = 0; picture(one); r = picture(one); check('with the display hidden a sign can still be read', len(r) == 1 and r[0][1] == (150, 330, 490, 440)); keys[72] = 1; picture(big); keys[72] = 0; picture(big)
    hudfile('80\r\n72\r\n0\r\n'); clock[0] += 1100; picture(big); check('and without a sign all is as before', len(picture(big)) == 7)
    state(3); picture(big); check('menus and talks keep their size', len(picture(big)) == 1); state(1); picture(big)
    mu.mem_write(fader + 0x78, struct.pack('<f', .5)); picture(big); cover = lambda: b.method(D, 83, 5, 2, pts((0, 0), (640, 0), (0, 480), (640, 480)), 20)
    check('while the picture goes dark the display keeps its size, and the dark is over all of it', len(picture(big)) == 7 and len(picture(cover)) == 1 and len(picture(big, cover)) == 8)
    shut = Obj(14, 'shut', {11: (lambda p, o, n, out, f: 0x8876086c, 20), 12: (lambda p: 0, 4), 13: (lambda p, q: (mu.mem_write(q, P(100, 0, 0, 0, 80, 0)), 0)[1], 8)}).p; b.method(D, 100, 0, shut, 0, 20)
    check('a cover that cannot be looked at is left whole', len(picture(lambda: b.method(D, 81, 5, 0, 2))) == 1); b.method(D, 100, 0, 0, 0, 0)
    deep_[0] = 0; check('also where there is nothing but the display', [len(picture(big)) for _ in range(3)] == [7] * 3); deep_[0] = 60; check('and when the next place comes', [len(picture(big)) for _ in range(3)] == [7] * 3)
    sign, pic = b.alloc(P(0)), b.alloc(P(0)); game['?ClearLoadingIcon@@YAXXZ'] = b.alloc(bytes.fromhex('d9ee33c0d91d') + P(0) + b'\xa2' + P(sign) + b'\xc3' + bytes(8)); game['?RemoveLoadingScreen@@YAXXZ'] = b.alloc(b'\x51\xc6\x05' + P(pic) + b'\0' + bytes(8))
    halt = b.alloc(b'\0' * 0x28 + b'\1' + b'\0' * 23); speed_ = game.get('?GetGameSpeed@@YAPAVCGameSpeed@@XZ'); game['?GetGameSpeed@@YAPAVCGameSpeed@@XZ'] = b.make(lambda: halt, 0)
    picture(big); check('and when the game stands still for it', len(picture(big)) == 7); mu.mem_write(fader + 0x78, bytes(4)); picture(big); check('standing still for something else is a menu', len(picture(big)) == 1)
    mu.mem_write(sign, P(1)); picture(big); check('the loading sign says that it is no menu', len(picture(big)) == 7); mu.mem_write(pic, P(1)); picture(big); check('a loading picture is left alone', len(picture(big)) == 1)
    mu.mem_write(pic, P(0)); mu.mem_write(sign, P(0)); mu.mem_write(halt + 0x28, b'\0'); picture(big); check('and afterwards all is as before', len(picture(big)) == 7); deep_[0] = 0; picture(big); check('without a scene and without loading it is a menu', len(picture(big)) == 1); deep_[0] = 60; picture(big); picture(big)
    for name in ('?MainMenuActive@@YA_NXZ', '?FrontEndGetActive@@YA_NXZ'):
        yes = [1]; game[name] = b.make(lambda: 0xab00 + yes[0], 0); picture(big); n1 = len(picture(big)); yes[0] = 0; picture(big); check('the menu to quit keeps its size', (n1, len(picture(big))) == (1, 7))
    speed = b.alloc(b'\0' * 64); game['?GetGameSpeed@@YAPAVCGameSpeed@@XZ'] = b.make(lambda: speed, 0); picture(big); n1 = len(picture(big)); mu.mem_write(speed + 0x28, b'\1'); picture(big); check('and all does while the game is stopped', (n1, len(picture(big))) == (7, 1)); mu.mem_write(speed + 0x28, b'\0'); picture(big)
    def press(): keys[72] = 1; picture(big); keys[72] = 0; picture(big)
    press(); check('the key hides it', picture(big, little) == [] and len(picture(allover)) == 1); state(3); picture(big); check('but not the menus', len(picture(big)) == 1); state(1); picture(big); press(); check('and shows it again', len(picture(big)) == 7)
    hudfile('125\r\n72\r\n0\r\n'); clock[0] += 1100; picture(big); r = picture(big); check('another size counts while the game runs', near(on(r[3][0], 10, 10), (12.5, 12.5)) and near(on(r[6][0], 630, 470), (627.5, 467.5)))
    # the quick menu: over two corners and the middle, one thing all the same
    hudfile('80\r\n72\r\n0\r\n'); clock[0] += 1100; quick = [1]; game['?QuickMenuIsActive@@YA_NXZ'] = b.make(lambda: 0xab00 + quick[0], 0); half = [(49, 48), (120, 90), (217, 150), (218, 158), (240, 200), (319, 220), (300, 258), (319, 344), (49, 353), (218, 400), (320, 420), (409, 400), (433, 443)]
    for size in (50, 80):
        hudfile('%d\r\n72\r\n0\r\n' % size); clock[0] += 1100; picture(big); r = picture(big); f_ = size / 100; to_ = lambda x, y: [on(m, x, y) for m, c in r if ins(c, *on(m, x, y))]
        check('the quick menu, %d%%: all of it goes the same way' % size, all(len(to_(x, y)) == 1 and near(to_(x, y)[0], (x * f_, 240 + (y - 240) * f_)) for x, y in half))
        check('quick menu, %d%%: the heroes beside it stay in their corner, the rest of the middle where it is' % size, near(to_(440, 400)[0], (640 - 200 * f_, 480 - 80 * f_)) and near(to_(630, 470)[0], (640 - 10 * f_, 480 - 10 * f_)) and near(to_(328, 200)[0], (328, 200)) and near(to_(300, 20)[0], (300, 20)))
        check('quick menu, %d%%: nothing is lost or drawn twice' % size, all(len(to_(x, y)) == 1 for x in range(3, 640, 13) for y in range(3, 480, 11)) and view['v'][:4] == (0, 0, 640, 480) and states.get(174) == 0)
    press(); r = picture(big); check('with the display hidden the quick menu is there, and nothing else', len(r) == 2 and all(len(to_(x, y)) == 1 for x, y in half) and not to_(440, 400) and not to_(328, 200) and view['v'][:4] == (0, 0, 640, 480)); press()
    hudfile('125\r\n72\r\n0\r\n'); clock[0] += 1100; picture(big); check('there is no room for a larger one', len(picture(big)) == 1); quick[0] = 0; picture(big); check('once it is closed all is as before', len(picture(big)) == 7)
    # letters: their places are worked out before, and their shader has no numbers
    code = P(0xfffe0101, 0x1f, 0x80000000, 0x900f0000, 0x1f, 0x8000000a, 0x900f0001, 1, 0xc00f0000, 0x90e40000, 1, 0xd00f0000, 0x90e40001, 0xffff); o = b.alloc(4); b.method(D, 91, b.alloc(code), o); letters[0] = b.u(o)
    other = P(0xfffe0101, 0x1f, 0x80000000, 0x900f0000, 9, 0xc0010000, 0x90e40000, 0xa0e40003, 0xffff); o = b.alloc(4); b.method(D, 91, b.alloc(other), o); usual = b.u(o)
    clip = lambda *q: b.alloc(b''.join(struct.pack('<5f', x / 320 - 1, 1 - y / 240, 0, 0, 0) for x, y in q))
    def text(): b.method(D, 92, letters[0]); b.method(D, 83, 5, 2, clip((500, 400), (600, 400), (500, 440), (600, 440)), 20); assert gs['vs',][0] == letters[0]; b.method(D, 92, usual)
    def flash(): b.method(D, 92, letters[0]); b.method(D, 83, 5, 2, clip((0, 0), (640, 0), (0, 480), (640, 480)), 20); b.method(D, 92, usual)
    at_ = lambda m, x, y: ((x / 320 - 1) * m[0] + m[3], (1 - y / 240) * m[5] + m[7]); px = lambda m, x, y: ((at_(m, x, y)[0] + 1) * 320, (1 - at_(m, x, y)[1]) * 240)
    for size, two in ((50, (570, 440)), (80, (528, 416)), (125, (465, 380))):
        hudfile('%d\r\n72\r\n0\r\n' % size); clock[0] += 1100; picture(big); drew.clear(); r = picture(text)
        if size > 100: # moved by a shader of ours, that reads the numbers
            check('letters, %d%%: a shader that can move them' % size, len(r) == 7 and drew[-1][0] not in (letters[0], usual, 0) and all(near(px(m, 500, 400), two) for m, c in r[6:]) and any('p,X' in s for _, s in compiled))
        else: check('letters, %d%%: they go with the rest' % size, len(r) == 7 and near(px(r[6][0], 500, 400), two) and drew[-1][0] == letters[0] and ins(r[6][1], *two))
        r2 = picture(big); check('and are where the frame around them is', near(on(r2[6][0], 500, 400), two)); check('a flash made that way is left alone', len(picture(flash)) == 1); check('the picture is whole again', view['v'][:4] == (0, 0, 640, 480) and states.get(174) == 0 and gs['vs',][0] == usual)
    hudfile('100\r\n72\r\n1\r\n'); clock[0] += 1100; picture(big); check('hidden from the start', picture(big) == []); press(); check('the original size is drawn once', len(picture(big)) == 1)
    os.remove(os.path.join(ROOT, 'runtime', 'hud.txt')); clock[0] += 1100; picture(big); check('without the file nothing is done', len(picture(big)) == 1); press(); check('nor by the key', len(picture(big)) == 1)
    # on the way to first person: the layer does the blur, under the display, which stays as chosen
    step_, b.step = getattr(b, 'step', 9000), 1000
    def moving(on): mu.mem_write(way + 376, P(on))
    check('the camera code is told that the layer blurs', b.u(way + 436) == 1)
    trails = lambda r: [i for i in range(len(r)) if who_[len(who_) - len(r) + i]]
    for wipe[0], size, n in ((w_, *x_) for w_ in (3, 2) for x_ in (('100\r\n0\r\n0\r\n', 1), ('80\r\n0\r\n0\r\n', 7), ('100\r\n72\r\n1\r\n', 0))): # where there is a sky, the game wipes only the depth
        hudfile(size); clock[0] += 1100; picture(big); picture(big); moving(2); log.clear(); rs, ts = [], []
        for _ in range(5): rs.append(picture(big)); ts.append(trails(rs[-1]))
        copies = log.count('copy'); moving(0); picture(big); r = picture(big)
        check('the display keeps its size on the way: %s %s' % ([len(x) for x in rs], ts), all(len(x) - len(t) == n for x, t in zip(rs, ts)) and len(r) == n)
        check('blurred before the display and not over it', ts == [[]] + [[0]] * 4 and copies == 5)
        k_ = struct.unpack('<f', blend[-1])[0]; check('what was seen before counts %.3f' % k_, .5 < k_ < 1)
        logged = open(os.path.join(ROOT, 'runtime', 'log.txt')).read(); check('the log counts them', '5 pictures, 4 of them blurred' in logged); check('drawn with a shader for all of the picture', all(e[0] not in (0, usual, *letters) for e, w_ in zip(drew, who_) if w_))
        check('and the states are those of the game again', states.get(27, 0) == 0 and gs['vs',][0] == usual and view['v'][:4] == (0, 0, 640, 480))
    moving(1); hudfile('80\r\n0\r\n0\r\n'); clock[0] += 1100; picture(big); picture(big); check('the blur of the game itself is left to it', trails(picture(big)) == []); moving(0); b.step = step_
    b.method(D, 16, b.alloc(P(640, 480) + b'\0' * 56)); check('its picture is given back', [e for e in log if e[0] == 'reset'][-1][1] == [])
    left = sum(o.kind == 'points' and o.refs != 1 for o in Obj.live.values()); check('nothing is kept', left == 0); print(open(os.path.join(ROOT, 'runtime', 'log.txt')).read()); sys.exit(check.bad > 0)
if LIFE: # leaves in the wind, and what flies around the heroes
    import math
    mu_mapped = lambda a: any(x <= a <= y for x, y, _ in mu.mem_regions())
    dv = dev['o']; vt_ = b.u(dv.p); b.step = 1000
    def own(i, f, pop): mu.mem_write(vt_ + 4 * i, P(b.make(f, pop, 'life%d' % i)))
    dot = lambda a, c: sum(x * y for x, y in zip(a, c)); cross = lambda a, c: (a[1] * c[2] - a[2] * c[1], a[2] * c[0] - a[0] * c[2], a[0] * c[1] - a[1] * c[0])
    AX, AY, A_, B_ = .9, .6, 1.0005, -.10005
    cam_, inner = b.alloc(b'\0' * 64), b.alloc(b'\0' * 0x120); mu.mem_write(cam_ + 0x34, P(inner)); cam = {}
    def look(at, yaw, pitch=-.1):
        f = (math.sin(yaw) * math.cos(pitch), math.sin(pitch), math.cos(yaw) * math.cos(pitch)); rr = (math.cos(yaw), 0, -math.sin(yaw)); u = cross(f, rr); cam.update(at=at, r=rr, u=u, f=f)
        mu.mem_write(inner + 0x90, struct.pack('<16f', *rr, 0, *u, 0, *f, 0, *at, 1))
    game['?GetCameraManager@@YAPAVCCameraManager@@XZ'] = b.make(lambda: 0x7777, 0); game['?GELGetRenderCamera@CCameraManager@@QAEPAVCCamera@@XZ'] = b.make(lambda: cam_, 0)
    team = b.alloc(b'\0' * 0x100); glob = b.alloc(P(team)); game['?PrintPlayerPosition@@YAXXZ'] = b.alloc(bytes.fromhex('558bec83e4f88b0d') + P(glob)); spots = []
    for i in range(4): pl = b.alloc(b'\0' * 64); he = b.alloc(b'\0' * 0x44 + P(pl)); mu.mem_write(team + 0x90 + 12 * i, P(he)); spots.append(pl + 0x18)
    heroes = lambda *l: [mu.mem_write(sp, struct.pack('<3f', *p)) for sp, p in zip(spots, l)]
    paused = [0]; game['?MainMenuActive@@YA_NXZ'] = b.make(lambda: paused[0], 0)
    # where the game keeps the place of what it draws and the matrix of the camera, and the code that says so
    if not mu_mapped(0x400000): mu.mem_map(0x400000, 0x500000)
    mu.mem_write(0x40003c, P(0x80)); mu.mem_write(0x400080 + 0x1c, P(0x3000 if PLACE else 0)); mu.mem_write(0x400080 + 0x2c, P(0x1000)); mu.mem_write(0x400080 + 0x50, P(0x45f000))
    code_ = b'\x56\xe8' + struct.pack('<i', 0x401100 - 0x401206) + b'\x83\xc4\x04\x68' + P(0x804d40) + b'\x56\x8d\x44\x24\x18\x50\xff\x15' + P(0x69a2ec)
    mu.mem_write(0x401200, code_); mu.mem_write(0x401020, code_); mu.mem_write(0x401100, bytes(36) + b'\xbf' + P(0x804d80) + b'\xf3\xa5') # the first of the two leads nowhere
    class Known(list): pass
    def keep(m, sight): # sight: rows, for a point in front of the matrix
        O, T = m.at; W = [[O[k][i] for k in range(3)] + [0] for i in range(3)] + [list(T) + [1]]
        mu.mem_write(0x804d40, struct.pack('<16f', *[x for r in sight for x in r])); mu.mem_write(0x804d80, struct.pack('<16f', *[x for r in W for x in r]))
        return [sum(W[c][k] * sight[k][r] for k in range(4)) for r in range(4) for c in range(4)]
    def clip(O, T): # what the game gives its shaders: rows of the matrix from a thing to the picture
        ax = [[O[k][i] for k in range(3)] for i in range(3)]; rel = [t - e for t, e in zip(T, cam['at'])]; row = lambda v: [dot(v, ax[0]), dot(v, ax[1]), dot(v, ax[2]), dot(v, rel)]
        x, y, w = row(cam['r']), row(cam['u']), row(cam['f']); r_ = Known([v / AX for v in x] + [v / AY for v in y] + [A_ * v for v in w[:3]] + [A_ * w[3] + B_] + w); r_.at = (O, T); return r_
    E_ = [[1, 0, 0], [0, 1, 0], [0, 0, 1]]
    def turned(a, size): c, s_ = math.cos(a), math.sin(a); return [[c * size, 0, s_ * size], [0, size, 0], [-s_ * size, 0, c * size]]
    mk = lambda m, *w: (lambda o: (b.method(D, m, b.alloc(P(*w)), o), b.u(o))[1])(b.alloc(4))
    M4 = (20, 0xc00f0000, 0x90e40000, 0xa0e40003)
    plainvs = mk(91, 0xfffe0101, 0x1f, 0x80000000, 0x900f0000, 0x1f, 0x80000005, 0x900f0001, *M4, 1, 0xe0030000, 0x90e40001, 0xffff)
    lampvs = mk(91, 0xfffe0101, 0x0002fffe, 0xc00f0000, 0x90e40000, 0x51, 0xa00f0010, 0, 0, 0, 0, 0x1f, 0x80000000, 0x900f0000, 0x1f, 0x80000005, 0x900f0001, 2, 0x800f0000, 0xa0e40009, 0x91e40000, *M4, 1, 0xe0070001, 0x80e40000, 1, 0xe0030000, 0x90e40001, 0xffff)
    skinvs = mk(91, 0xfffe0101, 0x1f, 0x80000000, 0x900f0000, 0x1f, 0x80000001, 0x900f0002, *M4, 0xffff)
    fullvs = mk(91, 0xfffe0101, 0x1f, 0x80000000, 0x900f0000, *[x for i in range(12) for x in (1, 0x800f0000 | i, 0x90e40000)], *M4, 0xffff)
    copyvs = mk(91, 0xfffe0101, 0x1f, 0x80000000, 0x900f0000, 1, 0x800f0000, 0x90e40000, *[x for i in range(1, 12) for x in (1, 0x800f0000 | i, 0x80e40000 | i - 1)], 20, 0xc00f0000, 0x80e4000b, 0xa0e40003, 0xffff)
    leaf, day, night = (new(4, 4, 1, 21 if n > 1 else DXT4, SKY[n]) for n in (1, 2, 3)); # as in the game
    other = new(4, 4, 1, 21, SKY[9])
    def run(text, v, const): # the game's kind of vertex shader, for one corner
        w = struct.unpack('<%dI' % (len(text) // 4), text); t = {}; out = {}; i = 1
        def rd(p):
            k, n = p >> 28 & 7, p & 0x7ff; x = {0: lambda: t[n], 1: lambda: v if n == 0 else [0, 0, 0, 1], 2: lambda: const[n]}[k](); x = [x[p >> 16 + 2 * j & 3] for j in range(4)]; return [-q for q in x] if p >> 24 & 15 == 1 else x
        def wr(p, x):
            k, n = p >> 28 & 7, p & 0x7ff; to = (t if k == 0 else out).setdefault((k, n) if k else n, [float('nan')] * 4)
            for j in range(4):
                if p >> 16 + j & 1: to[j] = x[j]
        while w[i] != 0xffff:
            op = w[i] & 0xffff
            if op == 0xfffe: i += 1 + (w[i] >> 16); continue
            if op == 0x51: i += 6; continue
            n = 1
            while w[i + n] >> 31: n += 1
            q = w[i + 1:i + n]; i += n
            if op == 0x1f: continue
            a = [rd(x) for x in q[1:]]; assert op != 19 or q[0] >> 16 & 15 in (2, 3), 'frc in vs.1.1 writes y or xy only'; assert sum(x >> 28 & 7 == 2 for x in set((x & 0x700007ff) for x in q[1:])) <= 1, 'two numbers in one step'
            wr(q[0], {1: lambda: a[0], 2: lambda: [x + y for x, y in zip(*a)], 4: lambda: [x * y + z for x, y, z in zip(*a)], 9: lambda: [dot(*a)] * 4, 11: lambda: [max(x, y) for x, y in zip(*a)], 19: lambda: [x - math.floor(x) if x == x else x for x in a[0]], 20: lambda: [dot(a[0], const[(q[2] & 0x7ff) + j]) for j in range(4)]}[op]())
        return out
    seen_, flown = [], []
    def vsc(p, r_, c, n): consts.update({r_ + i: struct.unpack('<4f', b.rd(c + 16 * i, 16)) for i in range(n)}); return 0
    consts = {9: (1, 2, 3, 0)}; own(94, vsc, 16)
    own(82, lambda *a: (seen_.append((gs.get(('vs',), (0,))[0], dict(consts), a[2:])), 0)[1], 28)
    own(83, lambda p, k, n, q, z_: (flown.append((k, n, z_, b.rd(q, 3 * n * z_), dict(states), gs.get(('vs',), (0,))[0], gs.get(('ps',), (0,))[0], dict(bound), view['v'], gs['const'][:16])), gs.__setitem__(('stream', 0), (0, 0, 0)), 0)[2], 20)
    o = b.alloc(4); b.method(D, 18, 0, 0, 0, o); back = b.u(o); b.method(back, 2); b.method(D, 37, 0, back)
    def matrix(m):
        if hasattr(m, 'at'): v_ = clip(E_, (0, 0, 0)); keep(m, [[v_[4 * r + c] for r in range(4)] for c in range(4)])
        b.method(D, 94, 3, b.alloc(struct.pack('<16f', *m)), 4)
    aside = new(512, 512, 1, 21, b''); o = b.alloc(4); b.method(aside.p, 18, 0, o); aside = b.u(o)
    def shade(things, sight, right=True): # the same things, as the sun sees them
        b.method(D, 37, 0, aside); seen_.clear()
        for m, tx, vs_, n in things: b.method(D, 65, 0, tx.p if tx else 0); b.method(D, 92, vs_); m = keep(m, sight); (right or mu.mem_write(0x804d80 + 48, struct.pack('<f', 77))); b.method(D, 94, 3, b.alloc(struct.pack('<16f', *m)), 4); b.method(D, 82, 4, 0, 0, 90, 0, n)
        r = list(seen_); b.method(D, 65, 0, other.p); b.method(D, 92, plainvs); b.method(D, 37, 0, back); return r
    def picture(things=(), sky=None): # things: matrix, texture, shader, number of triangles
        b.stub_ = None; seen_.clear(); flown.clear(); b.method(D, 41); b.method(D, 43, 0, 0, 2, 0, 0, 0); b.method(D, 92, plainvs)
        if sky: b.method(D, 65, 0, sky.p); matrix(clip(E_, cam['at'])); b.method(D, 82, 4, 0, 0, 9, 0, 3)
        b.method(D, 65, 0, other.p)
        for i in range(30): matrix(clip(E_, (i, 0, 3))); b.method(D, 82, 4, 0, 0, 9, 0, 3)
        del seen_[:]
        for m, tx, vs_, n in things: b.method(D, 65, 0, tx.p); b.method(D, 92, vs_); matrix(m); b.method(D, 82, 4, 0, 0, 90, 0, n)
        b.method(D, 65, 0, other.p); b.method(D, 92, plainvs); r = list(seen_); states[195] = 7; b.method(D, 47, b.alloc(struct.pack('<4I2f', 0, 0, 640, 480, 0, 2 ** -18))); matrix([2 / 640, 0, 0, -1, 0, -2 / 480, 0, 1, 0, 0, 1, 0, 0, 0, 0, 1]); b.method(D, 82, 4, 0, 0, 9, 0, 3); b.method(D, 42); b.method(D, 17, 0, 0, 0, 0); return r
    look((0, 1.6, -5), 0); heroes((0, 0, 0), (2, 0, 1), (900, 0, 0), (float('nan'), 0, 0))
    def place(x, i, corner): # where a corner is in the world, from what the shader puts out
        vs_, c, _ = x[i]; o_ = run(Obj.live[vs_].text, list(corner) + [1], c)[4, 0]; w = o_[3]; return tuple(cam['at'][k] + cam['r'][k] * o_[0] * AX + cam['u'][k] * o_[1] * AY + cam['f'][k] * w for k in range(3))
    away = lambda p, q: math.dist(p, q)
    for _ in range(4): picture()
    big = turned(1.1, 2.5); P0 = (3.2, 2.1, 4.4); T1, T2 = (1, .5, 2), (3, 0, 4)
    def inside(O, T, p): rel = [x - y for x, y in zip(p, T)]; s2 = sum(O[k][0] ** 2 for k in range(3)); return tuple(sum(O[k][i] * rel[k] for k in range(3)) / s2 for i in range(3))
    def things(): return [(clip(E_, T1), leaf, plainvs, 30), (clip(big, T2), leaf, lampvs, 31), (clip(E_, T1), other, lampvs, 30), (clip(E_, T1), other, plainvs, 33), (clip(E_, T1), leaf, skinvs, 34), (clip(E_, T1), leaf, fullvs, 35), (clip(E_, T1), leaf, copyvs, 36)]
    path, worst, whole, still = [], 0, [], 0
    for i in range(240):
        look((math.sin(i / 40), 1.6, -5 + i / 60), .3 * math.sin(i / 30)); b.step = 1; b.ticks = getattr(b, 'ticks', 0) + 166000; x = picture(things())
        p1, p2 = place(x, 0, inside(E_, T1, P0)), place(x, 1, inside(big, T2, P0)); p3 = place(x, 2, inside(E_, T1, P0)); worst = max(worst, away(p1, p2), away(p1, p3), away(p1, place(x, 6, inside(E_, T1, P0)))); path.append(p1); whole.append(max(away(place(x, k, inside(E_, T1, P0)), P0) for k in (4, 5))); still = max(still, away(place(x, 3, inside(E_, T1, P0)), P0), away(place(x, 4, inside(E_, T1, P0)), place(x, 5, inside(E_, T1, P0))))
    check('leaves are drawn with another shader, the rest is not', x[0][0] not in (plainvs, lampvs) and x[1][0] not in (plainvs, lampvs) and x[3][0] == plainvs)
    check('the same leaves again without their texture move too', x[2][0] == x[1][0]); check('those with bones, and those without room for it, keep their shader', x[4][0] == skinvs and x[5][0] == fullvs)
    check('what is at one place in the world moves alike, however it is turned and large: %.5f m apart' % worst, worst < 2e-3)
    check('those whose shader cannot be changed sway as a whole, %.1f cm at most, and leave the rest alone: %.5f m' % (max(whole) * 100, still), .03 < max(whole) < .14 and min(whole) < .02 and still < 2e-3)
    far_ = [away(p, P0) for p in path]; steps = [away(p, q) for p, q in zip(path, path[1:])]
    check('leaves move %.1f cm at most, and %.1f mm in a picture' % (max(far_) * 100, max(steps) * 1000), .03 < max(far_) < .14 and max(steps) < .012 and min(far_) < .03)
    other_ = [place(x, 0, inside(E_, T1, (P0[0] + d_, P0[1], P0[2]))) for d_ in (0, .3, 3)]; off_ = [tuple(p[k] - P0[k] - (d_ if k == 0 else 0) for k in range(3)) for p, d_ in zip(other_, (0, .3, 3))]; check('not all of them at once', away(off_[0], off_[1]) > .002 and away(off_[0], off_[2]) > .005)
    check('the shader of the game is set again', gs['vs',][0] == plainvs)
    if PLACE: # the shadows
        import numpy as np
        sun = [[.05, 0, .01, 0], [.02, .03, .04, 0], [0, -.05, .012, 0], [.1, -.2, .3, 1]]; lamp = [[.9, 0, .1, .1], [.2, .6, .5, .5], [0, -.7, .8, .8], [1, 2, 9, 9.5]]; gap = whole_ = rest_ = 0; went = []
        for i in range(200):
            look((math.sin(i / 40), 1.6, -5 + i / 60), .3 * math.sin(i / 30)); b.ticks += 166000; t_ = things(); sh = {}
            for name, S in (('sun', sun), ('lamp', lamp)):
                sh[name] = []
                for (vs_, c, _), (m, *_r) in zip(shade(t_[:2] + t_[3:6] + [(t_[0][0], None, plainvs, 37)], S), t_[:2] + t_[3:6] + [t_[0]]):
                    o_ = run(Obj.live[vs_].text, list(inside(*m.at, P0)) + [1], c)[4, 0]; q_ = np.linalg.solve(np.array(S).T, np.array(o_)); sh[name].append(tuple(q_[:3] / q_[3]))
            x = picture(t_); lit = [place(x, k, inside(*t_[k][0].at, P0)) for k in (0, 1, 3, 4, 5)] + [P0]
            for l_ in sh.values(): gap = max(gap, *(away(p, q) for p, q in zip(l_, lit))); went.append(away(l_[0], P0)); whole_ = max(whole_, away(l_[3], P0)); rest_ = max(rest_, away(l_[2], P0), away(l_[5], P0))
        check('shadows of leaves go with them: %.5f m apart, %.1f cm at most, whole ones %.1f cm' % (gap, max(went) * 100, whole_ * 100), gap < 2e-3 and .03 < max(went) < .14 and .03 < whole_ < .14)
        check('shadows of all else stay: %.6f m' % rest_, rest_ < 1e-3)
        x = shade(things()[:2], sun, False); check('where the place does not fit the matrix nothing is touched', [q[0] for q in x] == [plainvs, lampvs]); check('and the shader is that of the game', gs['vs',][0] == plainvs)
    else: x = shade(things()[:2], [[.05, 0, 0, 0], [0, .05, 0, 0], [0, 0, .05, 0], [0, 0, 0, 1]]); check('without the place shadows are left alone', [q[0] for q in x] == [plainvs, lampvs])
    # what flies
    def go(n, sky, *h, dt=166000):
        r = []
        for _ in range(n):
            b.ticks += dt; picture(sky=sky)
            if h: heroes(*h[0](_))
            r.append(list(flown))
        return r
    def bugs(f): # the middle of each body, in the world
        k, n, z_, d_, *_ = f; q = [struct.unpack('<12f', d_[i * 48:i * 48 + 48]) for i in range(3 * n)]; assert z_ == 48 and k == 4
        w_ = lambda c: tuple(cam['at'][k] + cam['r'][k] * c[0] * AX + cam['u'][k] * c[1] * AY + cam['f'][k] * c[3] for k in range(3)); bod = [c for c in q if c[6] == 1]; assert all(abs(c[2] - (A_ * c[3] + B_)) < 1e-3 for c in q)
        return [tuple(sum(w_(c)[k] for c in bod[i:i + 6]) / 6 for k in range(3)) for i in range(0, len(bod), 6)]
    look((0, 2.2, -9), 0); check('none without a sky', not any(go(20, None))); f = go(120, day); assert not any(math.isnan(x_) for x_ in struct.unpack('<%df' % (len(f[-1][0][3]) // 4), f[-1][0][3])); check('butterflies under a bright sky: %d' % len(bugs(f[-1][0])), len(f[-1]) == 1 and 10 <= len(bugs(f[-1][0])) <= 14)
    g_ = f[-1][0]; check('drawn with the depth of the scene, and with the picture so far', g_[4][7] == 1 and g_[4][14] == 1 and g_[4][23] == 4 and g_[4][27] == 1 and g_[7][0])
    check('at its own depth, though the game has squeezed it for the display: %s' % (g_[8],), g_[8][:4] == (0, 0, 640, 480) and g_[8][4:] == (0, 1) and g_[4][195] == 0 and view['v'][4:] == (0, 2 ** -18) and states[195] == 7)
    ps_day = g_[6]; allb = [p for x_ in go(600, day) for p in bugs(x_[0])]; near_ = [min(math.dist((p[0], p[2]), (h[0], h[2])) for h in ((0, 0, 0), (2, 0, 1))) for p in allb]
    check('they stay around the heroes: %.1f m at most, half of the time within %.1f; heights %.1f to %.1f' % (max(near_), sorted(near_)[len(near_) // 2], min(p[1] for p in allb), max(p[1] for p in allb)), max(near_) < 6.5 and min(p[1] for p in allb) > 0 and max(p[1] for p in allb) < 3.6)
    states.update({7: 1, 14: 1, 23: 2, 27: 0, 22: 3}); was_ = dict(states); go(3, day); check('and all states are those of the game again', {k: v for k, v in states.items() if k in was_} == was_ and gs['vs',][0] == plainvs)
    def running(i): look((0, 2.2, -9 + i * .1), 0); return ((0, 0, i * .1), (2, 0, 1 + i * .1), (900, 0, 0), (float('nan'), 0, 0))
    r_ = go(300, day, running)[-1]; bz = [p[2] - 30 for p in bugs(r_[0])]; check('they catch up with who runs at 6 m a second: %.1f m behind at most' % -min(bz), min(bz) > -7 and len(bz) > 6)
    paused[0] = 1; q1 = bugs(go(1, day)[-1][0]); q2 = bugs(go(20, day)[-1][0]); check('they stand still while the game is stopped', all(math.dist(a, c) < 1e-3 for a, c in zip(q1, q2))); paused[0] = 0
    f = go(200, night); check('moths in the dark world, and no butterflies', len(f[-1]) == 1 and f[-1][0][6] != ps_day); check('one fades away while the other comes', any(len(x_) == 2 for x_ in f)); f = go(200, None); check('and none inside', not f[-1])
    zn_ = b.alloc(b'\0' * 0x60); wd_ = b.alloc(P(0, 0, 0, zn_, 0)); game['?GetWorld@@YAPAVCWorld@@XZ'] = b.make(lambda: wd_, 0); go(150, day); mu.mem_write(zn_ + 0x50, P(6)); f = go(1, day)
    check('none in a house with a window to the sky, from the first picture', not f[-1] and not any(go(60, day))); mu.mem_write(zn_ + 0x50, P(4)); check('and outside again', any(go(60, day)))
    # with the wings of the game: a picture of them comes along, and the body is a part of it
    os.makedirs(os.path.join(ROOT, 'runtime', 'wings'), exist_ok=True); open(os.path.join(ROOT, 'runtime', 'wings', 'w.dds'), 'wb').write(b'DDS ' + P(124, 0, 4, 8, 32, 0, 1) + bytes(44) + P(32, 0x41, 0, 32, 0xff0000, 0xff00, 0xff, 0xff000000, 0x1000) + bytes(16) + bytes(range(128)))
    effects(wind_, 'shaders\\x.hlsl\tDay\ts\t%s\twings\\w.dds\t2\n' % (BUG % (14000, 1000))); clock[0] += 1100; look((0, 2.2, -9), 0); heroes((0, 0, 0)); f = go(150, day)[-1]; q_ = [struct.unpack('<12f', f[0][3][i * 48:i * 48 + 48]) for i in range(3 * f[0][1])]
    check('wings of the game: no body, up to the middle, and the picture is there', len(f) == 1 and all(c[6] == 0 for c in q_) and f[0][1] % 4 == 0 and Obj.live[f[0][7][1]].w == 8 and struct.unpack('<4f', gs['const'][:16])[3] != 2)
    effects(wind_, 'shaders\\x.hlsl\tDay\ts\t%s\twings\\gone.dds\t2\n' % (BUG % (14000, 1000))); clock[0] += 1100; f = go(150, day)[-1]; check('without the picture they are painted', any(struct.unpack('<12f', f[0][3][i * 48:i * 48 + 48])[6] == 1 for i in range(3 * f[0][1])) and not f[0][7][1])
    # whole insects from pictures of the mod: some of each, a body that stays still between wings that know their side
    BUG2 = 'shaders\\x.hlsl\tDay\ts\t%d 9000 1100 3500 500 2400 1000 0 7000 1000 -1000 400 100 200\twings\\w.dds\t3w\n'
    effects(wind_, BUG2 % 6000); clock[0] += 1100; f = go(150, day)[-1]; q_ = [struct.unpack('<12f', f[0][3][i * 48:i * 48 + 48]) for i in range(3 * f[0][1])]; ks = struct.unpack('<4f', f[0][9])[3]
    bug_ = [q_[i:i + 18] for i in range(0, len(q_), 18)]; check('whole insects from pictures: %d, as many of each kind %s' % (len(bug_), (ks, [round(x_[0][7], 2) for x_ in bug_])), sorted(int(x_[0][7] * 3) for x_ in bug_) == [0, 0, 1, 1, 2, 2] and ks == -3)
    w_ = lambda c: tuple(cam['at'][k] + cam['r'][k] * c[0] * AX + cam['u'][k] * c[1] * AY + cam['f'][k] * c[3] for k in range(3)); fine_ = []
    for x_ in bug_:
        side = {s_: [(c, w_(c)) for c in x_ if c[10] == s_ and c[6] == 0] for s_ in (-1, 1)}; bod = [(c, w_(c)) for c in x_ if c[6] == 1]; pt = lambda l, a, b_: next(p for c, p in l if c[4] == a and c[5] == b_)
        head, tail = pt(side[1], 0, 0), pt(side[1], 0, 1); long_ = math.dist(head, tail); fwd = [(p - q) / long_ for p, q in zip(head, tail)]; tip = lambda s_: [p - q for p, q in zip(pt(side[s_], 1, 0), head)]; rt = cross((0, 1, 0), fwd)
        mid = [(p + q) / 2 for p, q in zip(pt(bod, 0, 0), pt(bod, 1, 0))]; wide = math.dist(pt(bod, 0, 0), pt(bod, 1, 0)); size_ = math.hypot(*tip(1)); up_ = max(abs(tip(s_)[1]) / size_ for s_ in (-1, 1))
        fine_.append((dot(tip(1), rt) > 0 > dot(tip(-1), rt), abs(long_ / size_ - 2) < .01, abs(wide / size_ - .72) < .01, math.dist(mid, head) < .01 * size_, up_ < .6, dot([q - p for p, q in zip(pt(bod, 0, 0), pt(bod, 1, 0))], rt) * dot([a_ - m_ for a_, m_ in zip(cam['at'], [(p + q) / 2 for p, q in zip(head, tail)])], cross(fwd, rt)) > 0))
    check('the right half on the right, the body in the middle, wings that beat no further than told: %s' % (fine_,), all(all(x_) for x_ in fine_))
    if os.environ.get('LIFE_PACK'): # what the layer draws with a real pack, to look at it
        import json, shutil; src_ = os.environ['LIFE_PACK']
        for n_ in ('shaders', 'wings'): shutil.copytree(os.path.join(src_, n_), os.path.join(ROOT, 'runtime', n_), dirs_exist_ok=True)
        for n_ in os.listdir(os.path.join(src_, 'textures')) if os.path.isdir(os.path.join(src_, 'textures')) else (): pass
        effects(*open(os.path.join(src_, 'effects.txt')).read().splitlines(True)); clock[0] += 1100; look((0, 1.9, -3.4), 0, -.1); heroes((0, 0, 0)); out_ = []
        for sky in (day, night): f = go(300, sky, dt=166000)[-90:]; out_.append([[(q[0][3].hex() if False else q[3].hex()) for q in x_] for x_ in f])
        json.dump(out_, open('/tmp/critters.json', 'w')); print('drawn', [len(x_[-1]) for x_ in out_])
    effects(wind_, 'shaders\\x.hlsl\tDay\ts\t%s\twings\\gone.dds\t2\n' % (BUG % (14000, 1000))); clock[0] += 1100
    look((0, 1.6, 30), 0); heroes((0, 0, 30.2)); f = go(200, day); close = [struct.unpack('<12f', f[-1][0][3][i * 48:i * 48 + 48]) for i in range(3 * f[-1][0][1])] if f[-1] else []; check('nothing flies into the eye', all(c[3] > .15 for c in close))
    if os.environ.get('LIFE_OUT'):
        effects('shaders\\x.hlsl\tDay\ts\t%s\n' % (BUG % (14000, 1000)), 'shaders\\y.hlsl\tNight\ts\t%s\n' % (BUG % (12000, 2000))); clock[0] += 1100
        import json; look((0, 1.9, -4.2), 0, -.12); heroes((0, 0, 0)); go(150, day); out_ = []
        for sky in (day, night):
            go(250, sky); out_.append([[f_[0][3].hex()] for f_ in go(24, sky) if f_])
        json.dump(out_, open(os.environ['LIFE_OUT'], 'w'))
    effects(); clock[0] += 1100; picture(); left = [x for x in go(3, day)]; check('without their shaders there is nothing', not any(left) and picture(things())[0][0] == plainvs)
    print(open(os.path.join(ROOT, 'runtime', 'log.txt')).read()); sys.exit(check.bad > 0)
if DEBUG:
    def present(): log.clear(); b.method(D, 17, 0, 0, 0, 0); return list(log)
    def lines(n): return open(os.path.join(ROOT, 'runtime', n), newline='').read().split('\r\n')
    check('the filter for crashes is set', hook[0] >= at)
    done = []; own = hook[0]
    name = b.alloc(b'testroom\0'); lvl = b.alloc(P(*[0] * 9, name)); world = b.alloc(P(0, 0, 0, 0, 0, 0))
    place = b.alloc(P(*[0] * 6) + struct.pack('<3f', 1.5, -2.25, 300)); ent = b.alloc(P(*[0] * 17, place)); scene_ = b.alloc(b'\0' * 0x90 + P(ent)); glob = b.alloc(P(scene_))
    game['?GetWorld@@YAPAVCWorld@@XZ'] = b.make(lambda: world, 0)
    game['?PrintPlayerPosition@@YAXXZ'] = b.alloc(bytes.fromhex('558bec83e4f88b0d') + P(glob))
    game['?GetDebugPad@@YAPAVCDebugPad@@XZ'] = b.make(lambda: 0x1234, 0)
    game['?DebugPad_ToggleFlyCamera@CDebugPad@@QAEXXZ'] = b.make(lambda: done.append(('camera', mu.reg_read(UC_X86_REG_ECX))), 0)
    game['?SetMasterGameSpeed@@YAXM@Z'] = b.make(lambda: done.append(('speed', struct.unpack('<f', P(b.arg(0)))[0])), -1)
    game['?PauseGame@@YAXXZ'] = b.make(lambda: done.append('pause'), 0); game['?UnpauseGame@@YAXXZ'] = b.make(lambda: done.append('on'), 0); game['?ToggleWireframe@@YAXXZ'] = b.make(lambda: done.append('wire'), 0)
    def press(k): keys[k] = 1; present(); present(); keys[k] = 0; present()
    press(0x74); press(0x77); check('without a level the camera and the pause do nothing', done == [])
    mu.mem_write(world + 12, P(lvl)); clock[0] += 600; present(); check('the level is noted', 'level: testroom' in lines('log.txt'))
    for k in (0x74, 0x75, 0x76, 0x76, 0x76, 0x77, 0x77, 0x7a): press(k)
    check('each key works once: ' + str(done), done == [('camera', 0x1234), ('speed', 0.25), ('speed', 3.0), ('speed', 1.0), 'pause', 'on', 'wire'])
    check('F6 notes the place', 'debug: testroom at 1.50 -2.25 300.00' in lines('log.txt'))
    older = b.make(lambda e: 7, 4); hook[0] = own
    mu.mem_map(0x400000, 0x300000); mu.mem_write(0x401000 - 5, b'\xe8\0\0\0\0'); mu.mem_write(0x402000 - 6, b'\xff\x15\0\0\0\0')
    f2 = b.alloc(P(0, 0x40555)); f1 = b.alloc(P(f2 + 0x10000, 0x401000)); mu.mem_write(f1, P(f1 + 64, 0x401000)); mu.mem_write(f1 + 64, P(0, 0))
    st = b.alloc(P(5, 0x402000, 0x403000, 0x401000))
    rec = b.alloc(P(0xc0000005, 0, 0, 0x407922, 2, 0, 0x10)); con = b.alloc(b'\0' * 0x9c + P(1, 2, 3, 4, 5, 6, f1, 0x407922, 0, 0, st) + b'\0' * 600); ep = b.alloc(P(rec, con))
    lvl2 = b.alloc(P(*[0] * 9, b.alloc(b'Outpost\0'))); mu.mem_write(world + 16, P(lvl2))
    v = b.call(own, ep); c = lines('crash.txt'); print('\n'.join(c))
    check('a crash is handed on', v == 0)
    want = ['time: 2026-12-23 03:40:12', 'error: c0000005 at Sudeki.exe+7922', 'access: reading 00000010', 'level: testroom', 'loading: Outpost', 'place: 1.50 -2.25 300.00', 'memory: 90 of 2047 MB of address space free', 'end']
    check('the report has all of it ' + str([w for w in want if w not in c]), all(w in c for w in want))
    i, j, k = c.index('calls:'), c.index('on the stack:'), c.index('modules:')
    check('the calls are followed', c[i + 1:j] == ['  Sudeki.exe+7922', '  Sudeki.exe+1000']); check('and found on the stack', c[j + 1:k] == ['  Sudeki.exe+2000', '  Sudeki.exe+1000'])
    b.call(own, ep); check('a crash within the report does not start another', lines('crash.txt') == c)
    b.call(at + pe.OPTIONAL_HEADER.AddressOfEntryPoint, at, 0, 0); check('the end is noted', lines('log.txt')[-2] == 'the game ended')
    sys.exit(check.bad > 0)
if DEPTH:
    import math
    def present(): log.clear(); b.method(D, 17, 0, 0, 0, 0); return list(log)
    check('anti-aliasing is left out', b.method(d3d, 11, 0, 1, 22, 1, 4, 0) == 0x8876086a and b.method(d3d, 11, 0, 1, 22, 1, 0, 0) == 0)
    def mkdepth(w, h, m=0): o = b.alloc(4); assert b.method(D, 29, w, h, 75, m, 0, 0, o, 0) == 0; return b.u(o)
    small = mkdepth(256, 256); check('other depth buffers are made as before', made == [(75, 0)] and small in Obj.live)
    z = mkdepth(640, 480); tex = [o for o in Obj.live.values() if getattr(o, 'f', 0) == 0x5a544e49]
    check('that of the screen can be read', len(made) == 1 and len(tex) == 1 and tex[0].pool == 0)
    o = b.alloc(32); b.method(z, 12, o); check('and claims to be what the game asked for', b.u(o) == 75)
    b.method(D, 39, z); real_z = now['ds']; check('it can be set', real_z in Obj.live and real_z != z)
    o = b.alloc(4); b.method(D, 40, o); check('and is handed back', b.u(o) == z); b.method(z, 2)
    o = b.alloc(4); b.method(D, 18, 0, 0, 0, o); back = b.u(o); b.method(back, 2); b.method(D, 37, 0, back)
    near, far, tx, ty = 0.5, 400.0, 0.9, 0.675
    A, B = far / (far - near), -near * far / (far - near)
    def persp(turn, size, away):  # rows of view * projection for an object that is turned and scaled
        c, s = math.cos(turn) * size, math.sin(turn) * size
        return [c / tx, 0, s / tx, 3, 0, size / ty, 0, 1, -s * A, 0, c * A, away * A + B, -s, 0, c, away]
    flat = [2 / 640, 0, 0, -1, 0, -2 / 480, 0, 1, 0, 0, 1, 0, 0, 0, 0, 1]
    def matrix(m, at=3): b.method(D, 94, at, b.alloc(struct.pack('<%df' % len(m), *m)), len(m) // 4)
    def world(n):
        for i in range(n): matrix(persp(i * 0.7, 1 + i % 3, 5 + i)); b.method(D, 82, 4, 0, 0, 9, 0, 3)
    def flats(n):
        matrix([0.] * 12 + flat, 0)
        for i in range(n): b.method(D, 81, 4, 0, 2)
    def frame(*parts):
        log.clear(); b.method(D, 41); b.method(D, 43, 0, 0, 3, 0, 0, 0)
        for f, n in parts: f(n)
        b.method(D, 42); b.method(D, 17, 0, 0, 0, 0); return list(log)
    def scene(l):  # how many draws of the game came before the effects of the scene, and how many effects
        i = [i for i, x in enumerate(l) if x[0] == 'draw' and x[7].get(1)]; return (l[:i[0]].count('game'), len(set(l[k][6] for k in i if l[k][6] == back)) and sum(l[k][6] == back for k in i)) if i else None
    frame((world, 100), (flats, 10))
    l = frame((world, 100), (flats, 10)); check('it learns where the menus begin ' + str(scene(l)), scene(l) in ((100, 2 + SHINE), (110, 2 + SHINE)))
    l = frame((world, 100), (flats, 10)); check('and runs before them: ' + str(scene(l)), scene(l) == (100, 2 + SHINE))
    d = [x for x in l if x[0] == 'draw']; t = tex[0].p
    d = d[36:]  # the search for the sun, the moon, the brightest sky and a sun by its look takes nine each
    if WIDE:
        w_ = d[:12]; mid = [x[6] for x in w_[:6]]; tx_ = [x[1] for x in w_]
        check('a first step that is spread: %d sizes down, up again, then the result' % len(mid), back not in [x[6] for x in w_[:11]] and w_[11][6] == back and len(set(tx_[1:6])) == 5 and tx_[7:11] == tx_[5:1:-1] and tx_[6] not in tx_[:6])
        k_ = [x[1] for x in l if x[0] == 'size' and len(x[1]) == 4 and x[1][3] == 0 and x[1][2] in (1, ) or x[0] == 'size' and len(x[1]) == 4 and .3 < x[1][2] < 1 and x[1][3] == 0][-10:]
        check('each knows the size of what it reads ' + str([round(1 / x[0]) for x in k_]), [round(1 / x[0]) for x in k_] == [320, 160, 80, 40, 20, 10, 20, 40, 80, 160])
        check('the result sees the picture, the depth and the soft light', w_[11][7][0] == w_[0][7][0] and w_[11][7][1] == t and w_[11][7][3] == tx_[1] and states.get(27) in (0, None))
        d = d[10:]
    check('light, first step, result, then the next, and the ordinary one at the end', SHINE or WIDE or [bool(x[7].get(1)) for x in d] == [True] * 3 + [False] and [x[6] == back for x in d] == [False, True, True, True] and d[0][7][1] == t and d[1][7].get(3) and d[1][7].get(2) and l[-1] == 'present' and l.index(d[3]) > len(l) - 6)
    check('the depth buffer is not in use while it is read, and is set again', all(x[8] == 0 for x in d[:3]) and now['ds'] == real_z and now['rt'] == back)
    c = [x for x in l if x[0] == 'size'][0][1][8:12]; check('the camera is found: ' + str(c), all(abs(x - y) < 2e-3 * abs(y) for x, y in zip(c, (A, B, tx, ty))))
    def longer(n):  # a thing that is three times as wide as high comes first, turned a little
        q = persp(.5, 1, 9); q[0] *= 3; q[4] *= 3; q[8] *= 3; q[12] *= 3; matrix(q); [b.method(D, 82, 4, 0, 0, 9, 0, 3) for _ in range(n)]
    frame((longer, 8), (world, 92), (flats, 10)); c = [x for x in frame((longer, 8), (world, 92), (flats, 10)) if x[0] == 'size'][0][1][8:12]; check('things that are longer one way do not change how much is in view: ' + str(c), all(abs(x - y) < 2e-3 * abs(y) for x, y in zip(c, (A, B, tx, ty))))
    ups = lambda l: [x for x in l if x[0] == 'size' and len(x[1]) == 20][0][1][16:20]
    check('upwards is known: ' + str(ups(l)), all(abs(x - y) < 1e-3 for x, y in zip(ups(l), (0, 1, 0, 1))))
    def tilted(n):  # the camera looks down; a few things lie on their side
        q = 0.4; R = [(1, 0, 0), (0, math.cos(q), math.sin(q)), (0, -math.sin(q), math.cos(q))]
        for i in range(n):
            t_ = i * 0.7; O = [(math.cos(t_), 0, math.sin(t_)), (0, 1, 0), (-math.sin(t_), 0, math.cos(t_))] if i % 4 else [(0, 1, 0), (-1, 0, 0), (0, 0, 1)]
            M = [[sum(R[a_][k] * O[k][b_] for k in range(3)) * (1 + i % 3) for b_ in range(3)] for a_ in range(3)]; w = 5 + i
            matrix([M[0][0] / tx, M[0][1] / tx, M[0][2] / tx, 1, M[1][0] / ty, M[1][1] / ty, M[1][2] / ty, 1, M[2][0] * A, M[2][1] * A, M[2][2] * A, w * A + B, *M[2], w]); b.method(D, 82, 4, 0, 0, 9, 0, 3)
    l = [frame((tilted, 100), (flats, 10)) for _ in range(3)][-1]; check('also when the camera looks down ' + str(ups(l)), all(abs(x - y) < 1e-3 for x, y in zip(ups(l), (0, math.cos(.4), -math.sin(.4), 1))))
    l = [frame((world, 60), (flats, 2), (world, 40), (flats, 10)) for _ in range(3)][-1]; check('a flat picture within the scene does not mislead it ' + str(scene(l)), scene(l) == (102, 2 + SHINE))
    l = [frame((world, 100), (flats, 5), (world, 3), (flats, 5)) for _ in range(3)][-1]; check('nor a few 3D things in the menus ' + str(scene(l)), scene(l) == (100, 2 + SHINE))
    l = [frame((world, 100)) for _ in range(3)][-1]; check('without menus they run at the end ' + str(scene(l)), scene(l) == (100, 2 + SHINE))
    l = [frame((world, 100), (lambda n: b.method(D, 43, 0, 0, 2, 0, 0, 0), 0), (world, 5)) for _ in range(3)][-1]; check('and before the depth is wiped ' + str(scene(l)), scene(l) == (100, 2 + SHINE))
    l = [frame((flats, 50)) for _ in range(3)][-1]; check('a menu without a scene is left alone', scene(l) is None and sum(x[0] == 'draw' for x in l) == 1)
    things = {k: Obj(10, 'of the game: ' + k, {}) for k in ('decl', 'vs', 'ps', 'vb')}; things['texture'] = new(4, 4, 1, 21, bytes(64)); kinds = things.values()
    def full(): return repr((sorted(gs.items(), key=repr), sorted(states.items()), view['v'], now['rt'], now['ds'], [o.refs for o in kinds]))
    def panel(n):  # as the game draws a panel: everything is set, then two draws in a row
        matrix([0.] * 12 + flat, 0); T_ = {k: o.p for k, o in things.items()}
        for i in range(4):
            b.method(D, 65, i, T_['texture'] if i != 2 else 0)
            for k in range(1, 12): b.method(D, 69, i, k, 100 * i + k)
        for k in range(1, 210): b.method(D, 57, k, 1000 + k)
        b.method(D, 109, 0, b.alloc(struct.pack('<16f', *range(16))), 4); b.method(D, 47, b.alloc(P(3, 4, 500, 400) + struct.pack('<2f', .25, .75))); b.method(D, 75, b.alloc(P(5, 6, 70, 80)))
        b.method(D, 92, T_['vs']); b.method(D, 107, T_['ps']); b.method(D, 100, 0, T_['vb'], 48, 24)
        b.method(D, 89, 0x142) if n == 2 else b.method(D, 87, T_['decl'])
        a = full(); b.method(D, 82, 5, 0, 0, 4, 0, 2); same_.append(a == full()); b.method(D, 82, 5, 0, 4, 4, 0, 2); same_.append(a == full())
        a = full(); before_.append(a)
    for n in (1, 2):
        same_, before_ = [], []; l = [frame((world, 100), (panel, n)) for _ in range(3)][-1]
        check('a panel of the menus finds all as the game left it, with the effects in between ' + str(scene(l)), scene(l) == (100, 2 + SHINE) and same_ == [True] * 6 and before_[-1] == full())
    for i in range(4): b.method(D, 65, i, 0)
    for k in range(1, 210): b.method(D, 57, k, 0)
    b.method(D, 92, 0); b.method(D, 107, 0); b.method(D, 100, 0, 0, 0, 0); b.method(D, 89, 0); check('and nothing of the game is held', all(o.refs == 1 for o in kinds)); b.method(things['texture'].p, 2)
    b.method(D, 47, b.alloc(P(0, 0, 640, 480) + struct.pack('<2f', 0, 1)))
    def shadow(n): b.method(D, 37, 0, dev['o'].target.p); world(50); flats(3); b.method(D, 37, 0, back)
    l = [frame((shadow, 0), (world, 100), (flats, 10)) for _ in range(3)][-1]; check('pictures drawn elsewhere do not count ' + str(scene(l)), scene(l) == (153, 2 + SHINE))
    if WATER:
        def words(*w): return b.alloc(P(*w, 0xffff))
        def mk(i, code): o = b.alloc(4); assert b.method(D, i, code, o) == 0; return b.u(o)
        ps = mk(106, words(0xffff0101, 0x0002fffe, 1, 2, 0x42, 0xb00f0000, 2, 0x800f0000, 0x90e40001, 0x90e40000, 5, 0x80070000, 0x80e40000, 0xb0e40000))
        other = mk(106, words(0xffff0101, 0x42, 0xb00f0000, 5, 0x800f0000, 0xb0e40000, 0x90e40000))
        # the vertex shader of the water as the game's own builder writes it
        LAKE = """vs.1.1
dcl_position0 v0
dcl_normal0 v1
dcl_texcoord0 v2
	mov	a0.x,c[8].x
	m4x4	r0,v0,c[3]
	add	r1,c[24],-v0
	dp3	r2.x,r1,r1
	rsq	r2.y,r2.x
	mul	r1,r1,r2.y
	dp3	r3.w,r1,v1
	sub	r4.x,c[0].wwww,r3.w
	mul	oD0.w,r4.x,c[40].x
	mov	oD1,c[41]
	add	r3.w,r3.w,r3.w
	mul	r3.xyz,v1.xyz,r3.w
	mov	r4.w,c[0].wwww
	mad	r4.xyz,-r3,c[40].w,r1
	dp3	r4.w,r4,r4
	rsq	r4.w,r4.w
	mul	r4,r4,r4.w
	mul	r1.w,r2.x,r2.y
	mad	r4.xyz,-r4,r1.w,c[24]
	m4x4	r1,r4,c[3]
	mul	r1.xyz,r1,c[1]
	mul	r1.xy,r1.xy,c[40].yz
	mov	r2,c[40]
	mul	r2.xy,c[2].xy,r2.yz
	dp4	r3.x,v0,c[6]
	mad	oT0.xy,r2.xy,r3.x,r1.xy
	mov	oT0.zw,r3.x
	add	r1,c[24],-v0
	mul	r1,r1.y,c[48].yxxx
	slt	r2,r1,c[0].xxxx
	mad	r1.w,r1.x,-r2.w,r1.w
	mov	oPos,r0
	dp4	r0.w,v0,c[6]
	max	oFog,r0.w,r1.w"""
        def tokens(text):
            ops = dict(mov=1, add=2, sub=3, mad=4, mul=5, rcp=6, rsq=7, dp3=8, dp4=9, min=10, max=11, slt=12, m4x4=20); out = [0xfffe0101]
            for line in text.split('\n')[1:]:
                p = line.replace(',', ' ').split()
                if not p: continue
                if p[0].startswith('dcl_'): out += [0x1f, 0x80000000 | {'position': 0, 'normal': 3, 'texcoord': 5}[p[0][4:-1]], 0x900f0000 | int(p[1][1:])]; continue
                out.append(ops[p[0]])
                for k, w in enumerate(p[1:]):
                    neg = w.startswith('-'); w = w.strip('-'); r, _, sw = w.partition('.')
                    base = {'oPos': 0xc0000000, 'oFog': 0xc0000001}.get(r)
                    if base is None: r = r.replace('[', '').replace(']', ''); kind = r.rstrip('0123456789'); base = {'r': 0x80000000, 'v': 0x90000000, 'c': 0xa0000000, 'a': 0xb0000000, 'oD': 0xd0000000, 'oT': 0xe0000000}[kind] | int(r[len(kind):])
                    if k == 0: out.append(base | (sum(1 << 'xyzw'.index(q) for q in sw) or 15) << 16)
                    else: sw = (sw or 'xyzw'); sw += sw[-1] * (4 - len(sw)); out.append(base | sum('xyzw'.index(q) << 2 * i for i, q in enumerate(sw)) << 16 | neg << 24)
            return out
        full_ = tokens(LAKE); eye_, tint_ = 24, 41
        vs = mk(91, words(*full_)); vs2 = mk(91, words(*tokens(LAKE.replace('mov	oD1', 'mov	oD0'))))
        lamp = mk(106, words(0xffff0101, 0x51, 0xa00f0000, 0, 0, 0x3f333333, 0x3f000000, 0x42, 0xb00f0000, 0x42, 0xb00f0001, 0x42, 0xb00f0003, 8, 0xb01f0001, 0xb4e40000, 0xb4e40001, 5, 0xb00f0003, 0xb0e40003, 0x90ff0001, 5, 0x80070000, 0xb0e40003, 0xb0e40001, 1, 0x80080000, 0xa0aa0000))
        vs3 = mk(91, words(*tokens('\tvs.1.1\ndcl_position0 v0\ndcl_normal0 v1\n\tm4x4\tr0,v0,c[3]\n\tmul\toD1.w,r3.x,c[50].x\n\tmov\toPos,r0')))
        dev['watched'] = {o.p for o in Obj.live.values() if o.kind == 'pixel shader'}
        def lake(p, v, n=2):
            def f(_):
                matrix(persp(0.3, 2, 9)); b.method(D, 92, v); b.method(D, 107, p); b.method(D, 57, 27, 1); b.method(D, 65, 1, 0)
                a = full(); [b.method(D, 82, 4, 0, 0, 9, 0, 3) for _ in range(n)]; same_.append(a == full()); b.method(D, 107, 0); b.method(D, 92, 0); b.method(D, 57, 27, 0)
            return f, 0
        b.method(D, 47, b.alloc(P(0, 0, 640, 480) + struct.pack('<2f', 0, 1)))
        for k in range(1, 210): b.method(D, 57, k, 0)
        def full(): return repr((sorted(gs.items(), key=repr), sorted(states.items()), dict(view), now['rt'], now['ds']))
        def full(): return repr((sorted(((k, v) for k, v in gs.items() if k != ('fvf',) or not gs.get(('decl',), (0,))[0]), key=repr), sorted(states.items()), dict(view), now['rt'], now['ds'])) # a format means nothing beside a layout
        if OVER:  # a shader that adds to the water of the game
            bufs_ = [Obj(14, 'buffer', {13: (lambda p, q: (mu.mem_write(q, P(100, 0, 0x200, 0, 1 << 19, 0)), 0)[1], 8)}) for _ in range(2)]; pos_, layout = [0, 0], Obj(10, 'of the game: layout', {}); gs['fvf',] = (0x112,)
            def sea2(sizes, lamps):  # two buffers of half a megabyte, used in turn and begun anew
                def f(_):
                    matrix(persp(0.3, 2, 9)); b.method(D, 92, vs); b.method(D, 107, ps); b.method(D, 57, 27, 1); b.method(D, 57, 19, 5); b.method(D, 57, 20, 6); b.method(D, 57, 195, 77)
                    for k in sizes:
                        if pos_[1] + 68 * 81 * k > 1 << 19: pos_[:] = [1 - pos_[0], 0]
                        b.method(D, 100, 0, bufs_[pos_[0]].p, pos_[1], 68); b.method(D, 87, layout.p)
                        for _ in range(1 + lamps): a = full(); b.method(D, 82, 4, 0, 0, 81 * k, 0, 128 * k); same_.append(a == full())
                        pos_[1] += 68 * 81 * k
                    b.method(D, 100, 0, 0, 0, 0); b.method(D, 89, 0x112); b.method(D, 107, 0); b.method(D, 92, 0); b.method(D, 57, 27, 0); b.method(D, 57, 195, 0)
                return f, 0
            same_ = []; [frame((world, 100), sea2([16, 16, 5], 2), (flats, 5)) for _ in range(2)]; l = frame((world, 100), sea2([16, 16, 5], 2), (flats, 5)); own = [x for x in l if x[0] == 'own']; k_ = ['game' if x[1] == ps else 'ours' for x in own]
            check('the game draws all of its water, and ours goes on top once for each piece ' + str(k_), k_ == ['game', 'ours', 'game', 'game'] * 3)
            check('it is laid over what is there', all(x[5] == 1 for x in own) and all(x[6] == ((2, 6, 0, 0xb6800000) if k == 'ours' else (5, 6, x[6][2], 77)) for x, k in zip(own, k_)))
            check('and the game finds all as it was, the layout of its points too', all(same_) and len(same_) == 27)
            check('it has the picture without the water', own[1][3][0] and own[1][3][1] and own[1][3][3])
            pos_[:] = [0, 0]; l = frame((world, 100), sea2([16] * 24 + [7], 2), (flats, 5)); k_ = ['game' if x[1] == ps else 'ours' for x in l if x[0] == 'own']; check('a very large sea has it everywhere: %d of 25' % k_.count('ours'), k_ == ['game', 'ours', 'game', 'game'] * 25)
            key[0] = 1; frame((world, 5)); key[0] = 0; frame((world, 5)); l = frame((world, 100), sea2([16, 5], 2), (flats, 5)); check('F9 leaves the water of the game alone', [x[1] for x in l if x[0] == 'own'] == [ps] * 6)
            print(open(os.path.join(ROOT, 'runtime', 'log.txt')).read()); sys.exit(check.bad > 0)
        same_ = []; [frame((world, 100), lake(ps, vs), (flats, 5)) for _ in range(2)]; b.method(D, 109, 0, b.alloc(bytes(128)), 8); l = frame((world, 100), lake(ps, vs), (flats, 5)); own = [x for x in l if x[0] == 'own']
        check('water is drawn with the shader of the mod, once for all its lamps', len(own) == 1 and own[0][1] not in (ps, other) and own[0][2] not in (vs, vs2))
        lt = [o for o in Obj.live.values() if getattr(o, 'w', 0) == 640 and o.f == 114]; check('with the picture, the distance and the light', len(lt) == 1 and own[0][3][1] == lt[0].p and own[0][3][0] and own[0][3][2] and own[0][5] == 0)
        c = own[0][4]; check('the colour comes from the constants its own shader names ' + str((c[12], c[28])), c[28] == tint_)
        cs, sn = math.cos(.3), math.sin(.3); check('and the directions of the view', all(abs(x - y) < 1e-3 for x, y in zip(c[16:19] + c[20:23] + c[24:27], (cs, 0, sn, 0, 1, 0, -sn, 0, cs))))
        check('everything is as before for the game ' + str(same_), all(same_) and len(same_) == 3); check('the scene effects still run before the menus ' + str(scene(l)), any(x[0] == 'draw' and x[6] == back for x in l))
        print(l.count('copy'), 'copies of the screen')
        l = frame((world, 100), lake(other, vs), (flats, 5)); check('other shaders are left alone', [x[1] for x in l if x[0] == 'own'] == [other] * 2)
        l = frame((world, 100), lake(ps, vs2), (flats, 5)); w_ = [x for x in l if x[0] == 'own']; check('water with a strange vertex shader is drawn too', len(w_) == 1 and w_[0][1] not in (ps, lamp))
        l = frame((world, 100), lake(lamp, vs3), (flats, 5)); w_ = [x for x in l if x[0] == 'own']; check('and the water of lamps, with its colour ' + str(w_ and w_[0][4][28]), len(w_) == 1 and w_[0][1] not in (ps, lamp) and 41 < w_[0][4][28] < 42)
        for _ in range(40): l = frame((world, 100), lake(lamp, vs3), (flats, 5))
        w_ = [x for x in l if x[0] == 'own']; check('which comes slowly, so that lamps do not make it flicker', 48 < w_[0][4][28] < 51)
        def two(_): lake(ps, vs)[0](0); matrix(persp(0.3, 2, 12)); b.method(D, 92, vs); b.method(D, 107, ps); b.method(D, 82, 4, 0, 0, 9, 0, 3); b.method(D, 107, 0); b.method(D, 92, 0)
        check('the same piece at another place is drawn', len([x for x in frame((world, 100), (two, 0), (flats, 5)) if x[0] == 'own']) == 2)
        place_, seabuf = [0], Obj(14, 'buffer', {13: (lambda p, q: (mu.mem_write(q, P(100, 0, 0x200, 0, 1 << 19, 0)), 0)[1], 8)})
        l = frame((world, 100), lake(ps, vs), (flats, 5)); q_ = [x[1] for x in l if x[0] == 'size' and len(x[1]) == 8][-1]; check('the sky begins at the horizon ' + str(q_[4:7]), all(abs(x - y) < 1e-3 for x, y in zip(q_[4:7], (0, ty, 0))))
        def sea(sizes, lamps=3, tints=None):  # as the game does it: sixteen patches at a time from one buffer, and each again for every lamp
            def f(_):
                matrix(persp(0.3, 2, 9)); b.method(D, 92, vs); b.method(D, 107, ps)
                for q, k in enumerate(sizes):
                    if tints: gs['vs number', tint_] = (*tints[q], 1)
                    b.method(D, 100, 0, seabuf.p, place_[0], 68)
                    for _ in range(1 + lamps): b.method(D, 82, 4, 0, 0, 81 * k, 0, 128 * k)
                    place_[0] += 68 * 81 * k
                b.method(D, 100, 0, 0, 0, 0); b.method(D, 107, 0); b.method(D, 92, 0)
            return f, 0
        l = frame((world, 100), sea([16, 16, 16, 16, 5]), (flats, 5)); w2_ = [x for x in l if x[0] == 'own']; check('all pieces of a large sea are drawn, each once: %d of 5' % len(w2_), len(w2_) == 5)
        A_, B_ = (.1, .2, .3), (.5, .4, .1); T_ = [A_, A_, A_, B_, B_]
        def colours(l): return [tuple(round(y, 3) for y in x[4][28:31]) for x in l if x[0] == 'own']
        for _ in range(500): l = frame((world, 100), sea([16, 16, 3, 16, 9], tints=T_), (flats, 5))
        check('its pieces have one colour, and another water has its own ' + str(colours(l)), colours(l) == T_)
        l = frame((world, 100), sea([16, 16, 7, 16, 1], tints=[(.2, .3, .3)] * 3 + [B_] * 2), (flats, 5)); q_ = colours(l)
        check('a new colour comes slowly, and for all of them at once ' + str(q_), len(set(q_[:3])) == 1 and .1 < q_[0][0] < .11 and q_[3:] == [B_, B_])
        del gs['vs number', tint_]
        import math as m_; e_ = w_[0][4][12:15]; m4 = persp(0.3, 2, 9); check('the eye is where the matrix has it ' + str(e_), all(abs(sum(m4[r_ * 4 + i_] * (list(e_) + [1])[i_] for i_ in range(4))) < 1e-3 for r_ in (0, 1, 3)))
        key[0] = 1; frame((world, 5)); key[0] = 0; frame((world, 5)); l = frame((world, 100), lake(ps, vs), (flats, 5)); check('F9 brings the water of the game back', [x[1] for x in l if x[0] == 'own'] == [ps] * 2); key[0] = 1; frame((world, 5)); key[0] = 0; frame((world, 5))
        frame((world, 100), lake(ps, vs), (flats, 5)); n = len(Obj.live); refs = [o.refs for o in Obj.live.values()]; [frame((world, 100), lake(ps, vs), (flats, 5)) for _ in range(10)]; check('nothing piles up with water', len(Obj.live) == n and [o.refs for o in Obj.live.values()] == refs)
        b.method(back, 2) if 0 else None; print(open(os.path.join(ROOT, 'runtime', 'log.txt')).read()); sys.exit(check.bad > 0)
    n = len(Obj.live); refs = [o.refs for o in Obj.live.values()]; [frame((world, 30), (flats, 5)) for _ in range(20)]; check('nothing piles up', len(Obj.live) == n and [o.refs for o in Obj.live.values()] == refs)
    def skytex(n):
        o = b.alloc(4); assert b.method(D, 23, 4, 4, 1, 0, 21, 1, o, 0) == 0; q = Obj.live[b.u(o)]
        for y in range(4): mu.mem_write(q.lev[0][0] + y * q.lev[0][1], SKY[n][16 * y:16 * y + 16])
        return q.p
    T = {n: skytex(n) for n in SKY}
    if SHINE and os.environ.get('DEBRIS_EXE'): # the game program with the code for broken things
        s_ = [s for s in g.sections if s.Name.startswith(b'.hexad')][0]; n_ = b.u(0x400000 + s_.VirtualAddress + 12); assert 0x400000 + s_.VirtualAddress < n_ < 0x400000 + s_.VirtualAddress + s_.Misc_VirtualSize
        mu.mem_write(n_ + 4, struct.pack('<4fI', 60, 41.25, 120, 50, 9) + b'9' * 65 + bytes(3) + b'1' * 65); clock[0] += 1100; frame((world, 30)); mu.mem_write(n_, P(1)); clock[0] += 1100; frame((world, 30)); clock[0] += 1100; frame((world, 30))
        text = open(os.path.join(ROOT, 'runtime', 'log.txt')).read(); check('what was found out about a broken thing is noted once', text.count('a broken thing: 9 parts, 60 long, sizes from 41, places from -1, colours from 50, ' + '9' * 65 + ' ' + '1' * 65) == 1)
    if SHINE and os.environ.get('DEBRIS_EXE') and any(s.Name.startswith(b'.hexam') for s in g.sections): # and for first person
        n_ = b.u(0x400000 + [s for s in g.sections if s.Name.startswith(b'.hexam')][0].VirtualAddress)
        def fp_(*v): mu.mem_write(n_ + 108, P(*v)); clock[0] += 1100; frame((world, 30)); clock[0] += 1100; frame((world, 30))
        fp_(1, 0, 0); fp_(1, 5, 1); fp_(2, 1, 1)
        text = [x for x in open(os.path.join(ROOT, 'runtime', 'log.txt')).read().splitlines() if 'first person' in x]; print(text); check('why first person is shown or not is noted once', len(text) == 4 and 'shown (key pressed 1' in text[1] and 'something else (key pressed 1 times, camera 1)' in text[2] and 'off (key pressed 2' in text[3])
    if SHINE:
        def mk(i, *w): o = b.alloc(4); assert b.method(D, i, b.alloc(P(*w, 0xffff)), o) == 0; return b.u(o)
        PLACE = [0x14, 0xc00f0000, 0x90e40000, 0xa0e40003]
        vs = mk(91, 0xfffe0101, 0x0002fffe, 0xc00f0000, 0xc00f0000, 0x1f, 0x80000000, 0x900f0000, 1, 0xb0010000, 0xa0000008, *PLACE, 1, 0xe0030000, 0x90e40002)
        vs2 = mk(91, 0xfffe0101, 1, 0xe0030000, 0x90e40002); ps = mk(106, 0xffff0101, 0x42, 0xb00f0000)
        b.method(D, 47, b.alloc(P(0, 0, 640, 480) + struct.pack('<2f', 0, 1)))
        def full(): return repr((sorted(gs.items(), key=repr), sorted(states.items()), dict(view), now['rt'], now['ds']))
        def thing(v, stage=1, turn=.3, n=1, part=6):
            def f(_):
                matrix(persp(turn, 2, 9)); b.method(D, 92, v); b.method(D, 107, ps); b.method(D, 57, 27, 1); b.method(D, 57, 14, 0); b.method(D, 57, 23, 3); b.method(D, 65, stage, T[part])
                a = full(); [b.method(D, 82, 4, 0, 0, 9, 0, 3) for _ in range(n)]; same_.append(a == full()); b.method(D, 65, stage, 0); b.method(D, 107, 0); b.method(D, 92, 0); b.method(D, 57, 27, 0)
            return f, 0
        same_ = []; l = [frame((world, 100), thing(vs, 1, .3, 3), thing(vs, 0, .8), (flats, 5)) for _ in range(3)][-1]; m = [x for x in l if x[0] == 'mask']
        check('armour is drawn once more for each thing, not for each lamp', len(m) == 2 and back not in (m[0][1], m[1][1]))
        check('with the shader for the stage of its map', m[0][5] != m[1][5] and ps not in (m[0][5], m[1][5]) and any('s1' in s and 'TEXCOORD1' in s and p == 'ps_2_0' for p, s in compiled))
        check('where nothing is in front, and all of it', m[0][3][23] == 4 and m[0][3][14] == 0 and m[0][3][27] == 0 and m[0][3][15] == 0 and m[0][2]['v'][:4] == (0, 0, 640, 480))
        w = struct.unpack('<%dI' % (len(Obj.live[m[0][4]].text) // 4), Obj.live[m[0][4]].text); check('its vertex shader hands on the place as well', m[0][4] == m[1][4] != vs and w == (0xfffe0101, 0x0002fffe, 0xc00f0000, 0xc00f0000, 0x1f, 0x80000000, 0x900f0000, 1, 0xb0010000, 0xa0000008, *PLACE, 0x14, 0xe00f0007, 0x90e40000, 0xa0e40003, 1, 0xe0030000, 0x90e40002, 0xffff))
        d = [x for x in l if x[0] == 'draw' and x[7].get(4)]; check('the shader of the mod gets it, in both steps', len(d) == 2 and {Obj.live[x[7][4]].f for x in d} == {112})
        check('the game finds all as it was ' + str(same_), all(same_) and len(same_) == 6)
        check('it starts anew with each picture', [i for i, x in enumerate(l) if x[0] == 'clear' and x[1] == 1 and i > 100] != [])
        l = frame((world, 100), (flats, 5)); check('without armour there is no shine', not [x for x in l if x[0] == 'mask' or x[0] == 'draw' and x[7].get(4)])
        l = frame((world, 100), thing(vs2), (flats, 5)); check('a shader without a place is left alone', not [x for x in l if x[0] == 'mask'])
        l = frame((world, 100), thing(vs, 1, .3, 1, 1), (flats, 5)); check('other maps are too', not [x for x in l if x[0] == 'mask' and x[4]])
        key[0] = 1; frame((world, 5)); key[0] = 0; l = frame((world, 100), thing(vs), (flats, 5)); check('F9 stops it', not [x for x in l if x[0] == 'mask']); key[0] = 1; frame((world, 5)); key[0] = 0; frame((world, 5))
        frame((world, 100), thing(vs), (flats, 5)); n = len(Obj.live); refs = [o.refs for o in Obj.live.values()]; [frame((world, 100), thing(vs), (flats, 5)) for _ in range(10)]; check('nothing piles up with armour', len(Obj.live) == n and [o.refs for o in Obj.live.values()] == refs)
        b.method(D, 39, 0); b.method(z, 2); b.method(D, 16, b.alloc(P(800, 600) + b'\0' * 56)); x = [x for x in log if x[0] == 'reset'][-1]; check('nothing of ours is in the way when the size changes ' + str(x[1]), x[1] == [])
        print(open(os.path.join(ROOT, 'runtime', 'log.txt')).read()); sys.exit(check.bad > 0)
    vp = b.alloc(P(0, 0, 640, 480) + struct.pack('<2f', 0, 1)); b.method(D, 47, vp); b.method(D, 57, 14, 1); b.method(D, 57, 7, 1)
    def skies(*parts):
        def f(n):
            for q in parts:
                if q: b.method(D, 65, 0, T[q])
                else: b.method(D, 65, 0, 0)
                world(1)
            b.method(D, 65, 0, 0)
        return f
    def masks(l): return [(x[1], x[2]['v'][:4], x[3].get(7)) for x in l if x[0] == 'mask']
    zw.clear(); l = [frame((skies(1, 3, 4, 2), 0), (world, 60), (flats, 5)) for _ in range(2)][-1]; m = masks(l)
    check('the sun and the moon go into pictures of their own ' + str(m), len(m) == 2 and m[0][0] != m[1][0] and all(x[1] == (0, 0, 256, 256) and x[2] == 0 for x in m))
    d = [x for x in l if x[0] == 'draw']; check('and are what is searched', [d[0][1], d[9][1]] == [m[0][0], m[1][0]] or (d[0][1] and d[9][1] and d[0][1] != d[9][1]))
    check('the sky does not write depth, the rest does ' + str((zw[-71:].count(0), states.get(14), states.get(7), view['v'][:4], now['rt'] == back, now['ds'] == real_z)), zw[-71:] == [0] * 6 + [1] * 65 and states[14] == 1 and states[7] == 1 and view['v'][:4] == (0, 0, 640, 480) and now['rt'] == back and now['ds'] == real_z)
    l = [frame((skies(1, 2), 0), (world, 60), (flats, 5)) for _ in range(2)][-1]; check('without a sun the star counts', len(masks(l)) == 1)
    l = [frame((world, 60), (skies(2), 0), (flats, 5)) for _ in range(2)][-1]; check('but not where there is no sky', len(masks(l)) == 0)
    def at(part, *where):
        def f(n): matrix(persp(*where)); b.method(D, 65, 0, T[part]); b.method(D, 82, 4, 0, 0, 9, 0, 3); b.method(D, 65, 0, 0)
        return f, 0
    l = [frame(at(1, 0, 1, 0), (world, 100), at(5, .5, 1, 0), (flats, 5)) for _ in range(2)][-1]; check('a sun of glow is found, long after the sky, by its middle', len(masks(l)) == 1)
    l = [frame(at(1, 0, 1, 0), (world, 100), at(5, .5, 3, 20), (flats, 5)) for _ in range(2)][-1]; check('a lamp with the same glow is not the sun', len(masks(l)) == 0)
    # the camera of the game says which way the sun is, and from then on it stays there
    vt_ = b.u(dev['o'].p); cam_ = b.alloc(bytes(64)); rc_ = b.alloc(bytes(0x200)); mu.mem_write(cam_ + 0x34, P(rc_)); mu.mem_write(rc_ + 0x90, bytes(64)); asked = tells_['asked']
    game['?GetCameraManager@@YAPAVCCameraManager@@XZ'] = b.make(lambda: 0x7777, 0); game['?GELGetRenderCamera@CCameraManager@@QAEPAVCCamera@@XZ'] = b.make(lambda: cam_, 0)
    def nrm(v): q = math.sqrt(sum(x * x for x in v)); return tuple(x / q for x in v)
    def axes(yaw, tilt): return (math.cos(yaw), 0, -math.sin(yaw)), (-math.sin(yaw) * math.sin(tilt), math.cos(tilt), -math.cos(yaw) * math.sin(tilt)), (math.sin(yaw) * math.cos(tilt), math.sin(tilt), math.cos(yaw) * math.cos(tilt))
    dot3 = lambda p, q: sum(x * y for x, y in zip(p, q))
    def place(way, v): r, u, f = axes(*v); w = dot3(way, f); return (0.5 + 0.5 * dot3(way, r) / w / tx, 0.5 - 0.5 * dot3(way, u) / w / ty) if w > 0 else None
    SUN, SPOT, MOON = nrm((.3, .45, 1)), nrm((-.6, .3, 1)), nrm((.1, .5, 1))
    lk, pics, ex = tells_['lk'], tells_['pics'], [0]
    found, looks = [[0.] * 20], [None]; tells_['found'] = found; amount, there = [.02], [(1, 1)] # how much white; how open and how white it is where the sun was learned
    def shot(yaw, tilt, mirror=1, sky=1, bright=.5, match=1, props=0, moon=0):
        pics[0] += 1
        r, u, f = axes(yaw, tilt); mu.mem_write(rc_ + 0x90, struct.pack('<16f', *[mirror * x for x in r], 0, *u, 0, *f, 0, 0, 0, 0, 1))
        def town(n):
            for i in range(n):
                t = (i * .3 - 5, 2 - i * .1, 5 + i); rot = (lambda q: q) if match and i % 3 else (lambda q: (q[0] * math.cos(i) + q[2] * math.sin(i), q[1], q[2] * math.cos(i) - q[0] * math.sin(i)))
                matrix([x / tx for x in (rot(r) if i >= props else [-q for q in rot(r)])] + [t[0]] + [x / ty for x in rot(u)] + [t[1]] + [x * A for x in rot(f)] + [t[2] * A + B] + [*rot(f)] + [t[2]]); b.method(D, 82, 4, 0, 0, 9, 0, 3)
        l = frame((skies(1, 3) if sky else skies(1, 4) if moon else skies(1), 0), (town, 90), (flats, 5)); four = [x[1] for x in l if x[0] == 'size' and len(x[1]) == 4]
        if any(k[0] == 1. and k[2:] == (1., 0.) for k in four): # a search is under way
            q, h_ = place(SUN, (yaw, tilt)) or (0, 0), place(SPOT, (yaw, tilt)) or (0, 0); found[0] = [x for v in ((*q, .5 if sky else 0, 1), (*(place(MOON, (yaw, tilt)) or (0, 0)), .5 if moon else 0, 1), (*h_, .5, bright), (*((looks[0] and place(looks[0], (yaw, tilt))) or (0, 0)), .4 if looks[0] and place(looks[0], (yaw, tilt)) else 0, amount[0]), (*there[0], 0, 1)) for x in v]
        return [k for k in four if k[3] == 1. and k[:3] != (0., 0., 0.) and k[2] >= .01]
    named.clear(); shot(.1, .2); few = len(named); check('the game is asked for its functions a few times for a picture, not for each thing: %d' % few, 0 < few < 20)
    close = lambda p, q, e=.004: p is not None and abs(p[0] - q[0]) < e and abs(p[1] - q[1]) < e
    for mirror in (1, -1): # the game may count its right side the other way round
        for i in range(2 if mirror > 0 else 130): shot(.1, .2, mirror)
        mu.mem_write(rc_ + 0x90, bytes(64))
        for i in range(60): k = shot(.1 + .001 * i, .2, mirror)
        check('the sun has a fixed direction, side %d: %s' % (mirror, k), len(k) == 2 and close(place(SUN, (.159, .2)), k[0]) and k[0][2] == 1 and close(place(SPOT, (.159, .2)), k[1]))
        r_ = []
        for i in range(120): v = (.159 + .02 * i, .2 + .3 * math.sin(i * .1)); k = shot(*v, mirror, sky=i % 5 != 0); w = place(SUN, v); r_.append(close(w, k[0], .02 * (1 + abs(w[0]))) if w and abs(w[0]) < 9 and k[0][0] != -9 else k[0][2] < .02)
        check('it stays there while one turns around, at the edge, outside and behind: %d of %d' % (sum(r_), len(r_)), all(r_))
        k = shot(math.pi, 0, mirror); check('behind the viewer there is no light from it, but no other sun either ' + str(k[0]), abs(k[0][2] - .011) < 1e-6)
    for i in range(20): k = shot(.1, .2, -1, props=20)
    check('things that are mirrored do not turn it round', len(k) == 2 and close(place(SUN, (.1, .2)), k[0]))
    n = asked[0]; [shot(.1, .2, -1) for _ in range(120)]; check('it is hardly asked for any more: %d' % (asked[0] - n), asked[0] - n <= 1); check('and the game never waits for the graphics card: %d' % len(lk), len(lk) > 9 and all(fl == 0 and w >= 3 for fl, w in lk))
    SPOT = nrm((.1, .2, 1)); [shot(.1, .2, -1, bright=.52) for _ in range(200)]; k = shot(.1, .2, -1); check('the brightest sky does not wander', close(place(nrm((-.6, .3, 1)), (.1, .2)), k[1]))
    [shot(.1, .2, -1, bright=.9) for _ in range(900)]; k = shot(.1, .2, -1); check('but a much brighter one counts', close(place(SPOT, (.1, .2)), k[1]))
    # a level whose sun has none of the known textures: new level, so that nothing is known
    def fresh():
        for m_ in (1, -1): # the side the game counts from changes, and with it everything is forgotten
            [shot(.1, .2, m_, sky=0) for _ in range(135)]
    looks[0] = None; fresh(); [shot(.1, .2, -1, sky=0) for _ in range(150)]; k = shot(.1, .2, -1, sky=0); check('without any sign of a sun there is none ' + str(k), len(k) == 1 and close(place(SPOT, (.1, .2)), k[0]))
    WHITE = nrm((.35, .4, 1)); looks[0] = WHITE; r_ = []
    for i in range(400):
        k = shot(.1, .2, -1, sky=0); r_.append(len(k))
        if len(k) == 2: break
    check('something white, small and round in the sky is the sun, after %d pictures: %s' % (len(r_), k), len(k) == 2 and close(place(WHITE, (.1, .2)), k[0]) and k[0][2] == 1 and len(r_) > 30)
    looks[0] = None; [shot(.1, .2, -1, sky=0) for _ in range(300)]; k = shot(.2, .3, -1, sky=0); check('it stays when it is hidden', len(k) == 2 and close(place(WHITE, (.2, .3)), k[0]))
    looks[0] = SPOT; n = asked[0]
    while asked[0] == n: shot(.1, .2, -1, sky=0)
    [shot(.1, .2, -1, sky=0) for _ in range(180)]; looks[0] = None; [shot(.1, .2, -1, sky=0) for _ in range(700)]; k = shot(.1, .2, -1, sky=0); check('and a flash of magic does not move it', len(k) == 2 and close(place(WHITE, (.1, .2)), k[0]))
    if WIDE: looks[0] = None; print('the rest is the same as without it'); print(open(os.path.join(ROOT, 'runtime', 'log.txt')).read()[-600:]); sys.exit(check.bad > 0)
    # into another view and back: the sun half behind a roof, a view full of mirrored things, one that was learned wrong
    HALF = nrm((.26, .4, 1)); looks[0] = HALF; amount[0] = .006; there[0] = (0, 0); [shot(.1, .2, -1, sky=0) for _ in range(800)]; k = shot(.1, .2, -1, sky=0)
    check('what is left of a sun behind a roof does not move it', len(k) == 2 and close(place(WHITE, (.1, .2)), k[0]))
    there[0] = (1, 1); [shot(.1, .2, -1, sky=0) for _ in range(800)]; k = shot(.1, .2, -1, sky=0); check('nor does another white cloud while the sun is there', close(place(WHITE, (.1, .2)), k[0]))
    looks[0] = WHITE; amount[0] = .02; [shot(.1, .2, -1, sky=0, props=80) for _ in range(100)]; k = shot(.1, .2, -1, sky=0); check('a view full of mirrored things changes nothing', len(k) == 2 and close(place(WHITE, (.1, .2)), k[0]))
    fresh(); looks[0] = HALF; amount[0] = .006; there[0] = (1, .5); [shot(.1, .2, -1, sky=0) for _ in range(200)]; k = shot(.1, .2, -1, sky=0); check('learned while it was half hidden', close(place(HALF, (.1, .2)), k[0]))
    looks[0] = WHITE; amount[0] = .02; r_ = next((i for i in range(900) if close(place(WHITE, (.1, .2)), (shot(.1, .2, -1, sky=0) + [(0, 0)])[0])), None); check('the whole sun puts it right, after %s pictures' % r_, r_ is not None and r_ < 500)
    looks[0] = SPOT; there[0] = (1, .05); r_ = next((i for i in range(900) if close(place(SPOT, (.1, .2)), (shot(.1, .2, -1, sky=0) + [(0, 0)])[0])), None); check('open sky where the sun should be: it is somewhere else, after %s pictures' % r_, r_ is not None and r_ < 500)
    there[0] = (1, 1)
    looks[0] = WHITE; [shot(.1, .2, -1) for _ in range(700)]; k = shot(.1, .2, -1); check('the sun that is known by its texture comes first', len(k) == 2 and close(place(SUN, (.1, .2)), k[0]))
    fresh(); [shot(.1, .2, -1, sky=0, moon=1) for _ in range(300)]; k = shot(.1, .2, -1, sky=0, moon=1); check('at night there is a moon and no white sun ' + str(k), len(k) == 2 and close(place(MOON, (.1, .2)), k[0]))
    looks[0] = None
    b.step = 9000; [frame((world, 100), (flats, 5)) for _ in range(260)]; b.step = 160000; frame((world, 100), (flats, 5)); b.step = 9000; [frame((world, 100), (flats, 5)) for _ in range(3)]; q = [x for x in open(os.path.join(ROOT, 'runtime', 'log.txt')).read().split('\n') if x.startswith('slow picture')]; check('a picture that takes long is told, with what was in it: ' + str(q), len(q) == 1 and '100 things' in q[0])
    mu.mem_write(rc_ + 0x90, bytes(64)); d = [x for x in frame((skies(1, 3), 0), (world, 60), (flats, 5)) if x[0] == 'draw']; check('without the camera it is searched for as before', bool(d[0][1]))
    game['?GetCameraManager@@YAPAVCCameraManager@@XZ'] = b.make(lambda: 0, 0)
    l = frame((skies(1, 3), 0), (world, 60), (flats, 5)); [x for x in l]; d = [x for x in frame((world, 60), (flats, 5)) if x[0] == 'draw']; check('out of view it is gone', not d[0][1] and not d[9][1])
    for q in T.values(): b.method(q, 2)
    b.method(D, 39, 0); check('the game can let go of it', b.method(z, 2) == 0 and t not in Obj.live)
    b.method(D, 16, b.alloc(P(800, 600) + b'\0' * 56)); x = [x for x in log if x[0] == 'reset'][-1]; check('nothing of ours is in the way when the size changes ' + str(x[1]), x[1] == [])
    clock[0] += 1100; present(); check('without depth only the ordinary one runs', scene(frame((world, 100), (flats, 5))) is None)
    z = mkdepth(800, 600); b.method(D, 16, b.alloc(P(800, 600) + b'\0' * 56)) if 0 else None; b.method(D, 39, z)
    text = open(os.path.join(ROOT, 'runtime', 'log.txt')).read(); print(text); check('the log says why', 'effect error in Rays: the depth' in text or 'effect error in Rays: it needs' in text)
    sys.exit(check.bad > 0)
def sqx(n):
    d = open(os.path.join(ROOT, n), 'rb').read(); w = struct.unpack('<I', d[-4:])[0]
    f, m, W, H = w >> 8 & 255, w >> 16 & 15, 1 << (w >> 20 & 15), 1 << (w >> 24 & 15)
    if f == 11:
        n = sum(W * H >> 2 * i for i in range(m)); pal = n + 31 & ~31; d = b''.join(d[pal + 4 * c:pal + 4 * c + 4] for c in d[:n]); f = 6
    return W, H, m, {12: DXT1, 15: DXT4, 6: 21, 7: 22}[f], d
for n in ('GROTESQUE.sqx', 'SFE_OPTION1.SQX', 'SFE_Background_Clouds1.sqx'):
    dds = None
    for kind in ('.old', '.new'):
        W, H, m, f, d = sqx(n + kind); t = new(W, H, m, f, d); b.method(D, 65, 0, t.p); r = bound[0]
        ok = r != t.p and r in Obj.live
        x = Obj.live[r] if ok else t
        src = [open(os.path.join(ROOT, 'runtime', 'textures', q), 'rb').read() for q in os.listdir(os.path.join(ROOT, 'runtime', 'textures'))]
        px = pixels(x, 0)
        check('%s%s: %dx%d becomes %dx%d with %d levels, the pixels of the DDS file' % (n, kind, W, H, x.w, x.h, len(x.lev)), ok and any(q[128:128 + len(px)] == px for q in src) and x.locked == 0 and t.locked == 0)
        before = b.heap; b.method(D, 65, 1, t.p); check('  a second use is found at once', bound[1] == r and b.heap == before)
        b.method(t.p, 2); check('  both go when the game lets go', t.p not in Obj.live and r not in Obj.live)
W, H, m, f, d = sqx('GROTESQUE.sqx.old')
t = new(W, H, m, f, b'\x55' * len(d)); b.method(D, 65, 0, t.p); check('an unknown texture is left alone', bound[0] == t.p)
for a, pitch, by, ro, *_ in t.lev[:1]:
    for y in range(ro): mu.mem_write(a + y * pitch, d[y * by:y * by + by])
b.method(D, 65, 0, t.p); check('no second look within a second', bound[0] == t.p)
clock[0] += 1100; b.method(D, 65, 0, t.p); check('one that was filled late is found then', bound[0] != t.p)
b.method(D, 65, 0, 0); check('no texture stays no texture', bound[0] == 0)
check('locks are balanced', b.depth == 0)
r = b.method(D, 47, 0x1234); check('other methods reach the real device', r == 0)

def present(): log.clear(); b.method(D, 17, 0, 0, 0, 0); return list(log)
l = present(); draws = [x for x in l if x[0] == 'draw']
check('three effects are drawn before the picture is shown', len(draws) == 3 and l[-1] == 'present' and l.count('copy') == 3)
check('the header and the numbers of the lines', all('sampler Screen' in s and '#line 1\n' in s for p, s in compiled[1:]) and [p for p, s in compiled] == ['vs_3_0'] + ['ps_3_0'] * 3)
v = draws[0][5]; check('the quad covers the screen, half a pixel over', abs(v[0] + 1 + 1 / 640) < 1e-6 and abs(v[1] - 1 - 1 / 480) < 1e-6 and v[22:24] == (1, 1) and draws[0][2:5] == (5, 2, 24))
check('size and time are given', [x for x in l if x[0] == 'size'][0][1][:2] == (640, 480))
n = len(Obj.live); [present() for _ in range(20)]; check('nothing piles up from picture to picture', len(Obj.live) == n and dev['o'].target.refs == 1 and dev['o'].zbuf.refs == 1)
key[0] = 1; l = present(); key[0] = 0; present(); check('F9 turns them off', not any(x[0] == 'draw' for x in l)); 
key[0] = 1; l = present(); key[0] = 0; check('and on', any(x[0] == 'draw' for x in l))
b.method(D, 16, b.alloc(P(800, 600) + b'\0' * 56)); r = [x for x in log if x[0] == 'reset'][0]; check('nothing of ours is in the way when the size changes ' + str(r[1]), r[1] == [])
l = present(); check('it goes on in the new size', [x for x in l if x[0] == 'size'][0][1][:2] == (800, 600))
fx = os.path.join(ROOT, 'runtime', 'effects.txt'); keep = open(fx).read()
open(os.path.join(ROOT, 'runtime', 'shaders', 'x.hlsl'), 'w').write('BROKEN'); open(fx, 'w').write('shaders\\x.hlsl\tMy one\n' + keep.split('\n')[0] + '\n'); os.utime(fx, (1, 1))
l1 = present(); clock[0] += 1100; l = present(); check('a changed list is read while the game runs, and one bad shader does not stop the others', sum(x[0] == 'draw' for x in l) == 1)
t2 = open(os.path.join(ROOT, 'runtime', 'log.txt')).read(); check('the log names the mistake', 'effect error in My one: (2): error X3000' in t2)
open(fx, 'w').write(keep)
a = b.alloc(4); b.method(D, 6, a); check('the device knows its maker', b.u(a) == d3d); b.method(d3d, 2)
if os.environ.get('SUDEKI_EXE'): # the game's own loader on top of the layer
    g = pefile.PE(os.environ['SUDEKI_EXE']); im = bytes(g.get_memory_mapped_image()); mu.mem_map(0x400000, len(im) + 0x1fffff & ~0xfffff); mu.mem_write(0x400000, im)
    pad[0] = 0  # the game copies all rows at once
    def patch(a, f, pop): mu.mem_write(a, b'\xe9' + struct.pack('<i', b.make(f, pop) - a - 5))
    patch(0x4a29d0, lambda: 0, -1); patch(0x64848a, lambda: b.alloc(max(16, b.arg(0))), -1); patch(0x6483df, lambda: 0, -1); patch(0x648191, lambda: 0, -1)
    patch(0x64e590, lambda: mu.mem_write(b.arg(0), b.rd(b.arg(1), b.arg(2))) or b.arg(0), -1); patch(0x5db520, lambda: mu.reg_read(UC_X86_REG_EDI) != 41, -1)
    mu.mem_write(0x7c31dc, P(D)); mu.mem_write(0x7643c8, P(8192, 8192)); mu.mem_write(0x7643ac, P(0)); mu.mem_write(0x7c31a4, P(b.alloc(P(0, 21, 21, 21, 21, 21, 21, 21, 21, 21, 21, 21))))
    for n in ('GROTESQUE.sqx', 'SFE_OPTION1.SQX', 'SFE_Background_Clouds1.sqx'):
        for kind in ('.old', '.new'):
            data = open(os.path.join(ROOT, n + kind), 'rb').read()
            v = [b.make(lambda p: 0, 4)] * 6
            f = b.alloc(P(b.alloc(P(b.make(lambda x: 0, 4), b.make(lambda p, c: mu.mem_write(p, data[:c]) or c, 8), 0, 0, 0, b.make(lambda: len(data), 0)))))
            patch(0x5e35e0, lambda: f, -1); r = b.alloc(P(b.alloc(b'T\0'), 0, 0, 0, 0xffff) + b'\0' * 12 + P(0x200) + b'\0' * 32)
            b.call(0x5f5460, r, eax=0, stdcall=False); t = b.u(r + 4); b.method(D, 65, 0, t); check('%s%s, loaded by the game itself, is replaced' % (n, kind), bound[0] != t and bound[0] in Obj.live)
            b.method(t, 2)
b.method(t if isinstance(t, int) else t.p, 2) if not os.environ.get('SUDEKI_EXE') else None
r = b.method(D, 2); check('the device goes at the end', r == 0 and dev['o'].p not in Obj.live)
b.method(d3d, 2); left = [o.kind for o in Obj.live.values() if o.kind not in ('target', 'depth', 'back buffer')]; check('and leaves nothing behind ' + str(left), not [x for x in left if 'texture 256' not in x])
print(open(os.path.join(ROOT, 'runtime', 'log.txt')).read()); print('seen', os.path.getsize(os.path.join(ROOT, 'runtime', 'seen.bin')) // 16)
sys.exit(check.bad > 0)
