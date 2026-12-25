// Smooth edges: softens stair steps. For use with shaders that need depth,
// which leave out the anti-aliasing of the game.
static const float Amount = 1.0;     // 0 to 1
static const float Threshold = 0.08; // 0.02 to 0.3, From contrast
static const float Width = 4.0;      // 1 to 8, Longest step in pixels

float Light(float2 at) { return dot(Pixel(at), float3(0.3, 0.59, 0.11)); }

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float3 c = Pixel(uv);
    float2 p = Size.zw;
    float m = dot(c, float3(0.3, 0.59, 0.11));
    float a = Light(uv + p * float2(-0.5, -0.5)), b = Light(uv + p * float2(0.5, -0.5));
    float d = Light(uv + p * float2(-0.5, 0.5)), e = Light(uv + p * float2(0.5, 0.5));
    float low = min(m, min(min(a, b), min(d, e))), high = max(m, max(max(a, b), max(d, e)));
    // The direction along the edge.
    float2 along = float2(d + e - a - b, a + d - b - e);
    float most = min(abs(along.x), abs(along.y)) + 0.004 + (a + b + d + e) * 0.03;
    along = clamp(along / most, -Width, Width) * p;
    float3 close = (Pixel(uv - along / 6) + Pixel(uv + along / 6)) / 2;
    float3 broad = close / 2 + (Pixel(uv - along / 2) + Pixel(uv + along / 2)) / 4;
    float w = dot(broad, float3(0.3, 0.59, 0.11));
    float3 soft = w < low || w > high ? close : broad;
    float edge = high - low > max(0.03, high * Threshold) ? 1 : 0;
    return float4(lerp(c, soft, Amount * edge), 1);
}
