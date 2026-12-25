// Ambient occlusion: soft shade in corners and where things meet.
// Uses the depth of the scene, so menus stay as they are.
static const float Strength = 1.0;  // 0 to 2
static const float Radius = 0.05;   // 0.01 to 0.2, Reach of the shade
static const float Contrast = 1.4;  // 0.5 to 3
static const float KeepLight = 0.4; // 0 to 1, Less on bright places
static const float FadeAt = 0.5;    // 0.05 to 1, Gone at this share of the view
static const float ShowOnly = 0.0;  // 0 to 1, Show only the shade

static const int Steps = 14;

// The step to the neighbour that lies on the same surface.
float3 Along(float3 p, float2 uv, float2 d)
{
    float3 a = Position(uv + d) - p, b = p - Position(uv - d);
    return abs(a.z) < abs(b.z) ? a : b;
}

// First step, in half size: how much around each place is closed in.
float4 first(float2 uv : TEXCOORD0) : COLOR
{
    uv += Size.zw * 0.25; // off the border between two pixels
    float3 p = Position(uv);
    float3 n = normalize(cross(Along(p, uv, float2(0, Size.w)), Along(p, uv, float2(Size.z, 0))));
    n *= dot(n, p) > 0 ? -1 : 1; // towards the eye
    float reach = Radius * p.z * View.w * 2;
    float turn = frac(52.9829189 * frac(dot(floor(uv * Size.xy / 2), float2(0.06711056, 0.00583715)))) * 6.2832;
    float shade = 0;
    for (int i = 0; i < Steps; i++)
    {
        float s, c, r = (i + 0.5) / Steps;
        sincos(turn + i * 2.399963, s, c);
        float2 at = uv + float2(c * Size.y * Size.z, s) * r * Radius;
        float3 v = Position(at) - p;
        float d = length(v) + 1e-5;
        // Counts when it stands out of the surface and is near.
        shade += saturate(dot(n, v) / d - 0.12) * saturate(1.5 - d / reach);
    }
    return float4(saturate(shade * 2 / Steps).xxx, 1);
}

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    // Smooths over the pattern of the first step, not over edges.
    float z = Distance(uv), sum = 0, total = 1e-4;
    for (int y = 0; y < 4; y++)
        for (int x = 0; x < 4; x++)
        {
            float2 at = uv + (float2(x, y) - 1.5) * 2 * Size.zw;
            float w = saturate(1.02 - abs(Distance(at) - z) / (z * 0.03));
            sum += First(at).r * w;
            total += w;
        }
    float3 c = Pixel(uv);
    float shade = pow(saturate(1 - sum / total), Contrast * 1.5);
    shade = lerp(1, shade, saturate(2 - 2 * z / (Farthest() * FadeAt)));
    shade = saturate(lerp(1, shade, Strength * (1 - KeepLight * dot(c, float3(0.3, 0.59, 0.11)))));
    return float4(lerp(c, 1, ShowOnly) * shade, 1);
}
