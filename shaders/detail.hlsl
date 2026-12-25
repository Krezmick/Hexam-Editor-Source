// Surface detail: makes stone, wood, cloth and ground look raised instead of
// flat. The game has no relief in its textures, so it is taken from their light
// and dark parts and lit from above and from the viewer's side.
static const float Relief = 1.3;    // 0 to 3, How deep the surface looks
static const float Shine = 0.25;    // 0 to 1.5, Highlights on the edges
static const float Fine = 1.0;      // 0 to 2, Small marks
static const float Coarse = 0.7;    // 0 to 2, Large forms
static const float Side = 0.5;      // -1 to 1, Light from the left or right
static const float FadeAt = 60.0;   // 5 to 200, Gone at this distance
static const float ShowOnly = 0.0;  // 0 to 1, Show only the light it adds

float Grey(float2 at) { return sqrt(dot(Pixel(at), float3(0.3, 0.59, 0.11))); }

float3 Along(float3 p, float2 uv, float2 d)
{
    float3 a = Position(uv + d) - p, b = p - Position(uv - d);
    return abs(a.z) < abs(b.z) ? a : b;
}

// How the brightness rises to the right and downwards, but not over the edge
// of a thing.
float2 Rise(float2 uv, float z, float size)
{
    float2 d = Size.zw * size;
    float2 a = float2(Distance(uv + float2(d.x, 0)), Distance(uv + float2(0, d.y)));
    float2 b = float2(Distance(uv - float2(d.x, 0)), Distance(uv - float2(0, d.y)));
    float2 same = step(abs(a - z), z * 0.02 * size + 0.02) * step(abs(b - z), z * 0.02 * size + 0.02);
    return same * float2(Grey(uv + float2(d.x, 0)) - Grey(uv - float2(d.x, 0)), Grey(uv + float2(0, d.y)) - Grey(uv - float2(0, d.y)));
}

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float3 c = Pixel(uv);
    float z = Distance(uv);
    float3 p = Position(uv);
    float3 across = Along(p, uv, float2(Size.z, 0)), down = Along(p, uv, float2(0, Size.w));
    float3 n = normalize(cross(down, across));
    n *= dot(n, p) > 0 ? -1 : 1; // towards the eye
    float2 rise = Rise(uv, z, 1) * Fine + Rise(uv, z, 2.5) * Coarse;
    rise = clamp(rise, -0.35, 0.35) * Relief * 1.6;
    float3 bent = normalize(n - normalize(across) * rise.x - normalize(down) * rise.y);

    float3 eye = normalize(-p);
    float3 light = normalize(Upward() * 0.9 + eye * 0.7 + float3(Side, 0, 0));
    float before = 0.45 + 0.55 * saturate(dot(n, light)), after = 0.45 + 0.55 * saturate(dot(bent, light));
    float3 half1 = normalize(light + eye);
    float gloss = pow(saturate(dot(bent, half1)), 24) - pow(saturate(dot(n, half1)), 24);
    float here = saturate(2 - 2 * z / FadeAt) * step(z, Farthest() * 0.9);
    float k = lerp(1, clamp(after / before, 0.5, 1.7), here);
    float s = max(gloss, 0) * Shine * here;
    return float4(saturate(lerp(c, 0.5, ShowOnly) * k + s * (0.3 + c)), 1);
}
