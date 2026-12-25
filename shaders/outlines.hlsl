// Comic outlines: dark lines where colours change, and fewer shades if wanted.
static const float Lines = 0.8;   // 0 to 1, Line strength
static const float Width = 1.0;   // 0.5 to 3, Line width
static const float Edge = 0.25;   // 0.05 to 1, Difference that makes a line
static const float Shades = 12;   // 3 to 64, Number of shades

float Light(float2 at) { return dot(Pixel(at), float3(0.299, 0.587, 0.114)); }

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float2 p = Size.zw * Width;
    float a = Light(uv + float2(-p.x, -p.y)), b = Light(uv + float2(0, -p.y)), c = Light(uv + float2(p.x, -p.y));
    float d = Light(uv + float2(-p.x, 0)), f = Light(uv + float2(p.x, 0));
    float g = Light(uv + float2(-p.x, p.y)), h = Light(uv + float2(0, p.y)), i = Light(uv + float2(p.x, p.y));
    float x = c + 2 * f + i - a - 2 * d - g;
    float y = g + 2 * h + i - a - 2 * b - c;
    float ink = saturate((sqrt(x * x + y * y) - Edge) / Edge);
    float3 o = Pixel(uv);
    o = floor(o * Shades + 0.5) / Shades;
    return float4(o * (1 - ink * Lines), 1);
}
