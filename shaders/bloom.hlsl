// Bloom: light spreads softly from bright places. It lies under the menus and
// the display, so text stays sharp.
static const float Amount = 0.35;   // 0 to 1, How strong
static const float Threshold = 0.6; // 0 to 1, From brightness
static const float Width = 0.6;     // 0 to 1, How far the light reaches
static const float Sky = 0.5;       // 0 to 1, How much the sky takes part

// What is brighter than the threshold. It begins gently, so that nothing
// flickers that is only just as bright.
float4 Bright(float2 at)
{
    float3 c = Pixel(at);
    float l = max(c.r, max(c.g, c.b));
    float over = saturate((l - Threshold + 0.1) / (1.101 - Threshold));
    c *= over * over * (3 - 2 * over) * lerp(1, Sky, step(Farthest() * 0.8, Distance(at)));
    return float4(c, 1) / (1 + l * over * 2); // a single bright pixel counts less, or it would sparkle
}

// First step, in half size: only what is bright. The editor spreads the result
// of a first step wherever a shader uses WideBlur, as far as Width says.
float4 first(float2 uv : TEXCOORD0) : COLOR
{
    float2 d = Size.zw;
    float4 sum = Bright(uv + d) + Bright(uv - d) + Bright(uv + float2(d.x, -d.y)) + Bright(uv + float2(-d.x, d.y));
    return float4(sum.rgb / sum.a, 1);
}

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float3 light = WideBlur(uv).rgb * Amount * 1.8;
    light = light / (1 + light * 0.4);
    return float4(1 - (1 - Pixel(uv)) * (1 - saturate(light)), 1);
}
