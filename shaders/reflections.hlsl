// Floor reflections: floors, paving and ground mirror what stands on them, as
// if polished or wet. Only what is in the picture can be mirrored. Water has a
// shader of its own.
static const float Strength = 0.5;   // 0 to 1.5
static const float Rough = 0.25;     // 0 to 1, Blurred like stone (1) or clear like glass
static const float Glance = 0.7;     // 0 to 1, Stronger at a flat angle
static const float Wet = 0.3;        // 0 to 1, Floors get darker
static const float Grass = 0.1;      // 0 to 1, How much green ground mirrors
static const float Flat = 0.9;       // 0.5 to 0.99, How level a floor must be
static const float Reach = 25.0;     // 2 to 100
static const float FadeAt = 60.0;    // 5 to 200, Gone at this distance

static const int Steps = 24;

float3 Along(float3 p, float2 uv, float2 d)
{
    float3 a = Position(uv + d) - p, b = p - Position(uv - d);
    return abs(a.z) < abs(b.z) ? a : b;
}

float2 OnScreen(float3 q) { return 0.5 + q.xy / max(q.z, 0.01) * float2(0.5, -0.5) / View.zw; }

// How much a place is a floor.
float Floor(float2 uv, float3 p)
{
    float3 n = normalize(cross(Along(p, uv, float2(0, Size.w)), Along(p, uv, float2(Size.z, 0))));
    n *= dot(n, p) > 0 ? -1 : 1;
    float3 c = Pixel(uv);
    float green = saturate((c.g - max(c.r, c.b)) / (c.g + 0.02) * 6);
    return saturate((dot(n, Upward()) - Flat) / (1 - Flat) * 2) * lerp(1, Grass, green) * saturate(2 - 2 * p.z / FadeAt);
}

// First step, in half size: what is mirrored, and how strongly.
float4 first(float2 uv : TEXCOORD0) : COLOR
{
    uv += Size.zw * 0.25;
    float3 p = Position(uv), up = Upward();
    float level = Floor(uv, p);
    float grain = frac(52.9829189 * frac(dot(floor(uv * Size.xy / 2), float2(0.06711056, 0.00583715))));
    float s, c;
    sincos(grain * 6.2832, s, c);
    float3 aside = normalize(cross(up, float3(0.31, 0.17, 0.93))), over = cross(up, aside);
    float3 n = normalize(up + (aside * c + over * s) * Rough * 0.09 * frac(grain * 7.13));
    float3 eye = normalize(p), ray = reflect(eye, n);

    float skin = 0.03 + p.z * 0.004, open = 1, last = 0, found = 0;
    for (int i = 0; i < Steps; i++)
    {
        float r = (i + 0.4 + grain * 0.6) / Steps;
        float t = r * r * Reach;
        float3 q = p + n * skin + ray * t;
        float in1 = q.z - Distance(OnScreen(q));
        float hit = open * step(0.0, in1) * step(in1, (t - last) * 1.2 + 0.25) * step(0.05, q.z);
        found += hit * lerp(last, t, 0.6);
        open -= hit;
        last = t;
    }
    // Where nothing stood in the way, the sky, if it is in the picture.
    float3 end = p + ray * lerp(found, Farthest() * 0.9, open);
    float2 at = OnScreen(end);
    float sky = step(Farthest() * 0.7, Distance(saturate(at)));
    float2 rim = saturate(min(at, 1 - at) * 8);
    float here = level * rim.x * rim.y * step(0.05, end.z) * lerp(1 - 0.6 * found / Reach, sky, open);
    here *= lerp(1, pow(1 - saturate(-dot(eye, up)), 3), Glance);
    return float4(Pixel(saturate(at)) * here, here);
}

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float z = Distance(uv), total = 1e-4;
    float4 sum = 0;
    for (int y = 0; y < 4; y++)
        for (int x = 0; x < 4; x++)
        {
            float2 at = uv + (float2(x, y) - 1.5) * 2 * Size.zw * (0.7 + Rough * 1.5);
            float w = saturate(1.02 - abs(Distance(at) - z) / (z * 0.03));
            sum += First(at) * w;
            total += w;
        }
    sum *= Strength / total;
    float3 c = Pixel(uv) * (1 - Wet * 0.4 * Floor(uv, Position(uv)));
    return float4(saturate(c * (1 - saturate(sum.a)) + sum.rgb), 1);
}
