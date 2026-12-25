// Contact shadows: soft shade under people and things, so that they stand on
// the ground instead of floating over it. Added to the game's own shadows.
static const float Strength = 0.7;   // 0 to 1
static const float Reach = 1.0;      // 0.1 to 4, How far a shadow goes
static const float Softness = 0.5;   // 0 to 1.5
static const float Thickness = 0.6;  // 0.05 to 2, How thick things are taken to be
static const float FollowSun = 0.0;  // 0 to 1, From the sun or the moon while it is in view (1)
static const float FadeAt = 50.0;    // 5 to 200, Gone at this distance
static const float ShowOnly = 0.0;   // 0 to 1, Show only the shadows

static const int Rays = 8;
static const int Steps = 8;

float3 Along(float3 p, float2 uv, float2 d)
{
    float3 a = Position(uv + d) - p, b = p - Position(uv - d);
    return abs(a.z) < abs(b.z) ? a : b;
}

// Which way the surface looks, towards the eye.
float3 Facing(float3 p, float2 uv)
{
    float3 n = normalize(cross(Along(p, uv, float2(0, Size.w)), Along(p, uv, float2(Size.z, 0))));
    return dot(n, p) > 0 ? -n : n;
}

float2 OnScreen(float3 q) { return 0.5 + q.xy / max(q.z, 0.01) * float2(0.5, -0.5) / View.zw; }

// First step, in half size: looks from each place towards the light. Sixteen
// neighbours, four by four, each look along other rays. Together they see the
// whole light evenly, and the second step puts them together.
float4 first(float2 uv : TEXCOORD0) : COLOR
{
    float2 cell = floor(frac(floor(uv * Size.xy * 0.5) * 0.25) * 4 + 0.5);
    float one = (cell.x + cell.y * 4 + 0.5) / 16, two = frac(one * 7), three = frac(one * 3 + 0.4);
    uv += Size.zw * 0.25;
    float3 p = Position(uv), n = Facing(p, uv);
    float3 sun = Sun();
    float3 to = normalize(float3((sun.x * 2 - 1) * View.z, (1 - sun.y * 2) * View.w, 1));
    float3 light = normalize(lerp(Upward(), to, FollowSun * saturate(sun.z * 4)));
    float3 aside = normalize(cross(light, float3(0.31, 0.17, 0.93))), over = cross(light, aside);

    float skin = 0.015 + p.z * 0.003, shade = 0;
    float3 from = p + n * skin;
    for (int k = 0; k < Rays; k++) // a cone of rays, as from a wide light
    {
        float s, c, off = sqrt(frac(two + k * 0.618034)) * (0.35 + Softness);
        sincos((k + one) * 6.283185 / Rays, s, c);
        float3 way = normalize(light + (aside * c + over * s) * off);
        float dark = 0;
        for (int i = 0; i < Steps; i++)
        {
            float r = (i + 0.2 + frac(three + k * 0.37) * 0.8) / Steps;
            r *= r;
            float3 q = from + way * r * Reach;
            float2 at = OnScreen(q);
            float in1 = q.z - Distance(at);
            // no hard yes or no: what is only just behind something, or far behind it, counts less
            float hit = saturate((in1 - skin * 0.5) / skin) * saturate(3 - 3 * in1 / (Thickness + skin) + 1);
            hit *= step(abs(at.x - 0.5), 0.5) * step(abs(at.y - 0.5), 0.5);
            dark = max(dark, hit * (1 - r * 0.8));
        }
        shade += dark;
    }
    shade = saturate(shade / Rays * 1.7);
    shade *= saturate(dot(n, light) * 3) * saturate(2 - 2 * p.z / FadeAt);
    return float4(shade.xxx, 1);
}

// Second step: a window of eight by eight of the first step that slides along
// without jumps. It holds each of the sixteen neighbours equally often, wherever
// it stands, so nothing of their pattern is left. Only what lies on the same
// surface counts, also where that leads away from the eye.
float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float3 p = Position(uv), n = Facing(p, uv);
    float2 cell = 2 * Size.zw, base = floor(uv / cell), part = uv / cell - base;
    float sum = 0, total = 0, tight = 0.02 + p.z * 0.012;
    for (int y = 0; y < 5; y++)
        for (int x = 0; x < 5; x++)
        {
            // each look takes in two by two; at the ends of the window only a part counts
            float2 k = float2(x, y), low = step(k, 0.5), high = step(3.5, k);
            float2 many = 2 - low * part - high * (2 - part);
            float2 at = (base - 3 + k * 2 + low * 0.5 * part / (2 - part) - high * 0.5) * cell;
            float2 off = float2(abs(dot(n, Position(at - cell * 0.5) - p)), abs(dot(n, Position(at + cell * 0.5) - p)));
            float w = (saturate(2 - max(off.x, off.y) / tight) + 1e-4) * many.x * many.y;
            sum += First(at).r * w;
            total += w;
        }
    return float4(lerp(Pixel(uv), 1, ShowOnly) * (1 - sum / total * Strength), 1);
}
