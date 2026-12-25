// Armour and weapon reflections: metal mirrors the place around it and flashes
// in the light. The game's own shine maps say where metal is, so skin, hair and
// cloth stay as they are.
static const float Strength = 0.6;   // 0 to 1.5
static const float Polish = 0.5;     // 0 to 1, Dull like iron (0) or clear like a mirror
static const float Sparkle = 0.8;    // 0 to 2, Flashes of light
static const float Tint = 0.7;       // 0 to 1, Gold mirrors like gold
static const float Rim = 0.6;        // 0 to 1, Stronger where it curves away
static const float Dents = 0.5;      // 0 to 2, Marks in the metal bend what it mirrors
static const float From = 0.08;      // 0 to 0.6, How shiny a thing must be
static const float FadeAt = 40.0;    // 5 to 150, Gone at this distance
static const float ShowOnly = 0.0;   // 0 to 1, Show only where metal is

// First step, in half size: the place around, softened.
float4 first(float2 uv : TEXCOORD0) : COLOR
{
    float3 sum = 0;
    for (int i = 0; i < 16; i++)
    {
        float s, c;
        sincos(i * 2.39996, s, c);
        sum += Pixel(saturate(uv + float2(c * Size.y * Size.z, s) * sqrt((i + 0.5) / 16) * lerp(0.13, 0.01, Polish)));
    }
    return float4(sum / 16, 1);
}

float3 Along(float3 p, float2 uv, float2 d)
{
    float3 a = Position(uv + d) - p, b = p - Position(uv - d);
    return abs(a.z) < abs(b.z) ? a : b;
}

float3 Facing(float3 p, float2 uv, float size)
{
    float3 n = normalize(cross(Along(p, uv, float2(0, Size.w * size)), Along(p, uv, float2(Size.z * size, 0))));
    return n * (dot(n, p) > 0 ? -1 : 1);
}

float Grey(float2 at) { return dot(Pixel(at), float3(0.3, 0.59, 0.11)); }

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float3 c = Pixel(uv);
    float2 d = Size.zw * 0.75;
    float m = Metal(uv) * 0.5 + (Metal(uv + d) + Metal(uv - d)) * 0.25;
    float3 p = Position(uv);
    m = smoothstep(From, From + 0.5, m) * saturate(2 - 2 * p.z / FadeAt);

    // The models have flat faces, so the direction is taken from near and far.
    float3 eye = normalize(p);
    float3 n = normalize(Facing(p, uv, 2) + Facing(p, uv, 6));
    float2 bump = float2(Grey(uv + float2(Size.z, 0)) - Grey(uv - float2(Size.z, 0)), Grey(uv - float2(0, Size.w)) - Grey(uv + float2(0, Size.w)));
    n = normalize(n - float3(clamp(bump, -0.3, 0.3) * Dents, 0));

    // What lies above, below and beside is taken from the picture itself.
    float2 at = 0.5 + float2(n.x, -n.y) * 0.49;
    float3 around = First(at).rgb;
    float high = dot(n, Upward());
    around *= (0.35 + 1.5 * around) * (1 + 0.9 * smoothstep(-0.1, 0.7, high) - 0.45 * smoothstep(0.1, 0.8, -high));
    float edge = pow(1 - saturate(-dot(n, eye)), 3);
    float3 tint = lerp(1, c / (max(c.r, max(c.g, c.b)) + 0.05), Tint);

    float3 sun = Sun();
    float3 light = sun.z > 0.05 ? normalize(float3((sun.xy * 2 - 1) * float2(View.z, -View.w), 1)) : float3(0, 1, 0);
    light = normalize(light * 0.6 + Upward() * 0.8 - eye * 0.7);
    float flash = pow(saturate(dot(n, normalize(light - eye))), lerp(14, 90, Polish)) * (0.6 + 0.4 * sun.z);

    float k = m * Strength;
    float3 r = c * (1 - 0.6 * saturate(k)) + around * tint * k * lerp(1.4, 0.8 + 2.4 * edge, Rim) + (0.35 + tint * 0.65) * flash * k * Sparkle;
    r = lerp(r, r / (1 + max(max(r.r, max(r.g, r.b)) - 1, 0)), 0.7); // bright metal keeps its colour
    return float4(saturate(lerp(m > 0 ? r : c, m, ShowOnly)), 1);
}
