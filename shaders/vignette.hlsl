// Vignette and film grain.
static const float Dark = 0.4;   // 0 to 1, Darker corners
static const float Grain = 0.05; // 0 to 0.3, Film grain

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float3 c = Pixel(uv);
    float2 d = uv - 0.5;
    c *= 1 - Dark * saturate(dot(d, d) * 2);
    float n = frac(sin(dot(uv * Size.xy + Time.y, float2(12.9898, 78.233))) * 43758.5453);
    c += (n - 0.5) * Grain;
    return float4(saturate(c), 1);
}
