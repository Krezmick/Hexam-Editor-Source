// Dreamlike: soft light and a slow shimmer. An example that moves with time.
static const float Soft = 0.4;    // 0 to 1, Softness
static const float Shimmer = 0.6; // 0 to 3, Movement in pixels
static const float Speed = 1.0;   // 0 to 4

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float2 p = Size.zw;
    uv += float2(sin(uv.y * 40 + Time.x * Speed), cos(uv.x * 40 + Time.x * Speed)) * p * Shimmer;
    float3 c = Pixel(uv);
    float3 b = Pixel(uv + p * 4) + Pixel(uv - p * 4) + Pixel(uv + p * float2(4, -4)) + Pixel(uv + p * float2(-4, 4));
    b = max(c, b * 0.25);
    return float4(lerp(c, 1 - (1 - c) * (1 - b * 0.6), Soft), 1);
}
