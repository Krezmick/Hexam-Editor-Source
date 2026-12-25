// HDR look: the bright parts get the range they lost, dark places open up, and
// light spreads from what is really bright, as a camera with a high range would
// show it. The game's picture has 8 bits, so this works on any screen; it does
// not switch the screen to HDR.
static const float Exposure = 1.0;   // 0.5 to 2
static const float Highlights = 0.6; // 0 to 1, How bright light sources become
static const float Shadows = 0.35;   // 0 to 1, Opens dark places
static const float Glow = 0.45;      // 0 to 1.5, Light around bright places
static const float GlowSize = 0.06;  // 0.01 to 0.15
static const float Punch = 0.3;      // 0 to 1, Contrast against what is near
static const float Colour = 1.1;     // 0 to 2, Colour strength
static const float Sky = 0.7;        // 0 to 1, How much the sky takes part

static const int Rings = 32;

float Lum(float3 c) { return dot(c, float3(0.2126, 0.7152, 0.0722)); }

// From the picture to light, with room above white.
float3 Light(float2 at)
{
    float3 c = Pixel(at);
    c *= c * (0.305306 * c + 0.682171) + 0.012523; // from sRGB
    float l = Lum(c), here = Distance(at) > Farthest() * 0.8 ? Sky : 1;
    return c / (1 - 0.9 * Highlights * here * l * l * l);
}

// First step, in half size: the glow, and how bright it is around here.
float4 first(float2 uv : TEXCOORD0) : COLOR
{
    float3 sum = 0;
    float around = 0, total = 0;
    for (int i = 0; i < Rings; i++)
    {
        float s, c, r = (i + 0.5) / Rings;
        sincos(i * 2.39996, s, c);
        float3 l = Light(saturate(uv + float2(c * Size.y * Size.z, s) * r * GlowSize));
        float w = 1.05 - r;
        sum += l * saturate(Lum(l) - 0.8) / (1 + 0.25 * Lum(l)) * w;
        around += sqrt(min(Lum(l), 1)) * w;
        total += w;
    }
    return float4(saturate(sum / total * 0.5), saturate(around / total));
}

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float3 c = Light(uv);
    float2 d = Size.zw * 2.5;
    float4 soft = (First(uv) * 2 + First(uv + d) + First(uv - d) + First(uv + float2(d.x, -d.y)) + First(uv + float2(-d.x, d.y))) / 6;

    // Dark places open up and bright ones are held back by how bright it is
    // around them, so that clouds, edges and small shadows keep their depth.
    float around = soft.a, dark = saturate(1 - around * 1.7);
    c *= Exposure * (1 + Shadows * 2.2 * dark * dark / (1 + 3 * Lum(c))) / (1 + 0.8 * saturate(around - 0.5));
    c *= pow(clamp((Lum(c) + 0.02) / (around * around * 0.8 + 0.02), 0.05, 8), Punch * 0.7);
    c += soft.rgb * Glow * (0.3 + 2.6 * (1 - around));

    // White is reached slowly, and very bright colours turn paler.
    c = c / (1 + max(c - 0.6, 0) * 0.8) * 1.04;
    float grey = Lum(c);
    c = max(grey + (c - grey) * Colour * (1 - 0.18 * saturate(grey * 1.6 - 0.6)), 0);

    c = saturate(1.055 * pow(max(c, 1e-6), 1 / 2.4) - 0.055 * step(0.0031, c));
    float grain = frac(52.9829189 * frac(dot(floor(uv * Size.xy) + frac(Time.x) * 7, float2(0.06711056, 0.00583715))));
    return float4(saturate(c + (grain - 0.5) / 255), 1); // no steps in the sky
}
