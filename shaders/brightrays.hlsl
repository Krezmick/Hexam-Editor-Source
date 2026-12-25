// God rays from bright places: beams away from one point of the picture.
// Works without depth and also indoors, but menus shine as well.
static const float Strength = 0.6;  // 0 to 2
static const float LightX = 0.5;    // 0 to 1, Light from the left or right
static const float LightY = 0.1;    // -0.5 to 1.5, Light from above or below
static const float Length = 0.6;    // 0.1 to 1
static const float Fade = 0.94;     // 0.85 to 1, How far they carry
static const float Threshold = 0.6; // 0 to 1, From brightness
static const float Warmth = 0.4;    // 0 to 1

static const int Steps = 32;

float3 Light(float2 at)
{
    float3 c = Pixel(at);
    float l = max(c.r, max(c.g, c.b));
    float inside = all(at == saturate(at)) ? 1 : 0;
    return c * inside * saturate((l - Threshold) / (1.001 - Threshold));
}

// First step, in half size: gathers the light on the way to the point.
float4 first(float2 uv : TEXCOORD0) : COLOR
{
    float2 go = (float2(LightX, LightY) - uv) * Length / Steps;
    float2 at = uv + go * frac(52.9829189 * frac(dot(floor(uv * Size.xy / 2), float2(0.06711056, 0.00583715))));
    float3 sum = 0;
    float w = 1, total = 0;
    for (int i = 0; i < Steps; i++)
    {
        sum += Light(at) * w;
        total += w;
        w *= Fade;
        at += go;
    }
    return float4(sum / total, 1);
}

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float3 rays = 0;
    for (int y = 0; y < 4; y++)
        for (int x = 0; x < 4; x++)
            rays += First(uv + (float2(x, y) - 1.5) * 2 * Size.zw).rgb;
    rays *= Strength / 8 * lerp(1, float3(1.15, 1.0, 0.75), Warmth);
    return float4(1 - (1 - Pixel(uv)) * (1 - saturate(rays)), 1);
}
