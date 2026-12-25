// God rays: beams of light from the sun or the moon, broken by what stands in
// front. The place of the light is fixed in the world, so the beams stay with it
// when you turn, and still come in from the side when it is just out of view.
static const float Strength = 0.6;  // 0 to 2
static const float Length = 0.95;   // 0.1 to 1
static const float Fade = 0.975;    // 0.85 to 1, How far they carry
static const float Spread = 0.28;   // 0.1 to 1.5, Size of the light
static const float Threshold = 0.5; // 0 to 1, Clouds darker than this hold light back
static const float Beams = 0.8;     // 0 to 1, Haze (0) or single beams (1)
static const float Close = 0.25;    // 0 to 1, On what is close by
static const float Warmth = 0.4;    // 0 to 1
static const float SkyFrom = 0.8;   // 0.05 to 1, Sky begins at this share of the view
static const float MoonFirst = 0.0; // 0 to 1, Moon before sun (1)
static const float Otherwise = 0.0; // 0 to 1, From the brightest sky if there is neither

static const int Steps = 40;

// x and y of the light, and how strong it is.
float3 Source()
{
    float3 a = Sun(), b = Moon();
    if (MoonFirst > 0.5) { float3 t = a; a = b; b = t; }
    float3 c = Brightest();
    c.z = saturate(c.z * 8) * Otherwise;
    return a.z > 0.01 ? a : b.z > 0.01 ? b : c;
}

// The moon is darker than the sun, so its light counts from a lower brightness.
bool Night()
{
    return MoonFirst > 0.5 || tex2Dlod(LightSpot, float4(0.5 / 3, 0.5, 0, 0)).z <= 0.01;
}

// Single beams around the source, slowly changing. No sky gives them by itself
// when it is bright all over.
float Beam(float2 uv, float2 from)
{
    float2 d = (uv - from) * float2(Size.x * Size.w, 1);
    float away = length(d), a = atan2(d.y, d.x + 1e-5);
    float b = saturate(0.5 + 0.2 * sin(a * 11 + Time.x * 0.13) + 0.17 * sin(a * 23 - Time.x * 0.19 + 1.7) + 0.13 * sin(a * 41 + Time.x * 0.11 + 4.1));
    return lerp(1, b * b * 2.6, Beams * 0.7 * saturate(away * 5));
}

// The light that comes from one place. The open sky around the sun is the lamp,
// whatever its colour, so everything that stands before the sky cuts the beams.
// Next to the picture it goes on as it is at the edge.
float3 Light(float2 at, float2 from)
{
    float2 here = clamp(at, Size.zw, 1 - Size.zw), gone = abs(at - here);
    float3 c = Pixel(here);
    float l = dot(c, float3(0.3, 0.59, 0.11)), low = Threshold * (Night() ? 0.25 : 1);
    float away = length((at - from) * float2(Size.x * Size.w, 1)) / Spread;
    float power = exp(-away * 1.6) * saturate(1 - (gone.x + gone.y) * 0.8);
    float open = step(Farthest() * SkyFrom, Distance(here)) * lerp(0.3, 1, saturate(l / max(low, 0.01) - 0.4));
    return lerp(c / max(l, 0.1), 1, 0.45) * open * power;
}

// First step, in half size: gathers the light on the way to the source. Sixteen
// neighbours look at places between each other's, and the second step evens them out.
float4 first(float2 uv : TEXCOORD0) : COLOR
{
    float2 cell = floor(frac(floor(uv * Size.xy * 0.5) * 0.25) * 4 + 0.5);
    float2 from = Source().xy;
    float2 go = (from - uv) * Length / Steps;
    float2 at = uv + go * (frac((cell.x + cell.y * 4) * 7 / 16) + 0.03);
    float3 sum = 0;
    float w = 1, total = 0;
    for (int i = 0; i < Steps; i++)
    {
        sum += Light(at, from) * w;
        total += w;
        w *= Fade;
        at += go;
    }
    return float4(sum / total, 1);
}

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float3 rays = 0;
    float2 mid = (floor(uv * Size.xy * 0.5) + 0.5) * 2 * Size.zw;
    for (int y = 0; y < 4; y++)
        for (int x = 0; x < 4; x++)
            rays += First(mid + (float2(x, y) - 1.5) * 2 * Size.zw).rgb;
    float3 from = Source();
    rays *= Strength * 0.16 * from.z * Beam(uv, from.xy);
    rays *= lerp(Close, 1, saturate(Distance(uv) / 60)); // it is the air that shines, and there is little of it in front
    rays /= 1 + rays; // never quite white
    rays *= lerp(1, float3(1.15, 1.0, 0.75), Warmth);
    return float4(1 - (1 - Pixel(uv)) * (1 - saturate(rays)), 1);
}
