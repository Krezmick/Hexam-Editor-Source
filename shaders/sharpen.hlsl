// Sharpen: brings out detail without bright edges around things.
static const float Strength = 0.5; // 0 to 1.5

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float2 p = Size.zw; // one pixel
    float3 c = Pixel(uv);
    float3 n = Pixel(uv - float2(0, p.y));
    float3 s = Pixel(uv + float2(0, p.y));
    float3 w = Pixel(uv - float2(p.x, 0));
    float3 e = Pixel(uv + float2(p.x, 0));
    float3 low = min(c, min(min(n, s), min(w, e)));
    float3 high = max(c, max(max(n, s), max(w, e)));
    float3 r = c + (c - (n + s + w + e) * 0.25) * Strength * 2;
    return float4(clamp(r, low, high), 1);
}
