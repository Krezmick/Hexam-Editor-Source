// Depth of field: what is out of focus gets soft. Put it last among the
// shaders that use depth. Menus and texts stay sharp.
static const float Strength = 0.7;  // 0 to 2, How soft it gets
static const float Start = 18.0;    // 1 to 200, Softness begins this far behind the focus
static const float Full = 80.0;     // 2 to 400, Fully soft this far behind it
static const float Near = 0.0;      // 0 to 1, Soft in front of the focus too
static const float Auto = 0.0;      // 0 to 1, Focus on what is in the middle (1)
static const float Focus = 0.0;     // 0 to 100, Fixed focus, when not on the middle
static const float Lights = 0.5;    // 0 to 2, Bright spots grow

static const int Taps = 22;

float InFocus()
{
    // The mean of several places, so that a small thing in the middle does not
    // make the focus jump.
    float sum = 0;
    for (int y = 0; y < 3; y++)
        for (int x = 0; x < 3; x++)
            sum += log(Distance(float2(0.44 + x * 0.06, 0.46 + y * 0.09)) + 0.01);
    return lerp(Focus, exp(sum / 9), Auto);
}

// How soft a distance is, from 0 to 1.
float Soft(float z, float focus)
{
    float behind = saturate((z - focus - Start) / max(Full - Start, 0.5));
    float front = saturate((focus - z) / max(focus, 0.5) * 1.5 - 0.2) * Near;
    return max(behind * (2 - behind), front);
}

// First step, in half size: the soft picture, and how soft it is.
float4 first(float2 uv : TEXCOORD0) : COLOR
{
    float focus = InFocus();
    float z = Distance(uv), mine = Soft(z, focus);
    float turn = frac(52.9829189 * frac(dot(floor(uv * Size.xy / 2), float2(0.06711056, 0.00583715)))) * 6.2832;
    float3 sum = Pixel(uv) * 0.2;
    float total = 0.2, wide = mine;
    for (int i = 0; i < Taps; i++)
    {
        float s, c, r = sqrt((i + 0.5) / Taps);
        sincos(turn + i * 2.399963, s, c);
        float2 at = saturate(uv + float2(c * Size.y * Size.z, s) * r * 0.018 * Strength * max(mine, Near));
        float there = Distance(at), its = Soft(there, focus);
        // Sharp things do not run into the soft, only soft ones over the sharp.
        float w = there < z - 0.5 ? its : max(its, 0.05);
        float3 p = Pixel(at);
        w *= 1 + pow(max(p.r, max(p.g, p.b)), 6) * Lights * 4;
        sum += p * w;
        total += w;
        wide = max(wide, there < z ? its * 0.9 : 0);
    }
    return float4(sum / total, wide);
}

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float4 soft = 0;
    for (int y = 0; y < 2; y++)
        for (int x = 0; x < 2; x++)
            soft += First(uv + (float2(x, y) * 2 - 1) * Size.zw) / 4;
    float much = max(Soft(Distance(uv), InFocus()), soft.a * Near);
    return float4(lerp(Pixel(uv), soft.rgb, saturate(much * 2 * min(Strength * 2, 1))), 1);
}
