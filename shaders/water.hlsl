// Water: the game draws its own water, with its waves and its colour, and this
// is laid over it: reflections of what stands in and around the water, a touch
// of the sky, the sun or the moon on the waves, and foam at the shore.
static const float Mirror = 1.0;     // 0 to 2, Reflections of things
static const float Sky = 0.5;        // 0 to 2, Colour of the sky on the water
static const float Glitter = 1.0;    // 0 to 3, Sun and moon on the waves
static const float Foam = 0.4;       // 0 to 1, White at the shore
static const float FoamWidth = 0.35; // 0.05 to 2, Width of the white
static const float Ripples = 0.5;    // 0 to 2, Height of the ripples
static const float Scale = 1.0;      // 0.2 to 4, Size of the ripples
static const float Speed = 1.0;      // 0 to 3, Speed of the ripples

// The slope of the surface at a place: five waves across each other. A wave
// that is finer than a pixel is left out, or it would flicker.
float3 Slope(float2 p, float pixel)
{
    float2 s = 0;
    float2 way = float2(0.8, 0.6);
    float size = 1.7 / Scale, high = 0.5, t = Time.x * Speed, lost = 0;
    for (int i = 0; i < 5; i++)
    {
        float seen = saturate(1.5 - size * pixel * 1.4);
        s += way * cos(dot(p, way) * size + t + s.x * 2) * high * seen;
        lost += high * (1 - seen);
        way = float2(way.x * -0.74 - way.y * 0.67, way.x * 0.67 - way.y * 0.74);
        size *= 1.83; t *= 1.27; high *= 0.72;
    }
    return float3(s * Ripples, lost);
}

// 0 at the edge of the picture, 1 well inside
float Within(float2 at)
{
    float2 e = min(at, 1 - at);
    return saturate(min(e.x, e.y) * 8);
}

// Lays one colour over what is there already.
float4 Lay(float4 under, float3 colour, float cover)
{
    return float4(lerp(under.rgb, colour, cover), lerp(under.a, 1, cover));
}

float4 water() : COLOR
{
    float2 along = ddx(Place.xz), across = ddy(Place.xz);
    float3 wave = Slope(Place.xz, sqrt(max(dot(along, along), dot(across, across))));
    float3 n = normalize(float3(wave.x, 0, wave.y) * 0.14 / (1 + Away * 0.02) + float3(Normal.x, max(Normal.y, 0.3), Normal.z));
    float light = dot(Air(), float3(0.3, 0.59, 0.11));
    float calm = 1 / (1 + Away * 0.04); // the shore is less sharp far away
    float way = max(Behind(At) - Away, 0) * Stretch; // through the water to the ground

    // What it reflects. In the picture the ray runs from here straight to the
    // place it would reach infinitely far away, and at the share s of that way it
    // is Away / (1 - s) from the eye. So a few steps lead along all of it, however
    // far the other shore is, up to the edge of the picture.
    float3 ray = reflect(-Eye, normalize(float3(n.x * 0.5, n.y, n.z * 0.5)));
    ray.y = abs(ray.y);
    float2 go = OnScreen(ray) - At;
    float2 out_ = (step(0, go) - At) / (abs(go) > 1e-5 ? go : 1e-5);
    float most = min(saturate(min(abs(out_.x), abs(out_.y))), 0.9995) * step(0.02, dot(ray, Forward));
    float open = 1, last = 0, lo = 0, hi = most, before = Away, sky = Farthest() * 0.5;
    for (int i = 1; i <= 20; i++)
    {
        float part = i / 20.0, s = most * part * (0.6 + 0.4 * part);
        float d = Away / (1 - s), z = Behind(Inside(At + go * s));
        // behind something now that it was in front of just before
        float hit = open * step(z, d) * step(before * 0.92 - 1, z) * step(z, sky);
        lo = lerp(lo, last, hit);
        hi = lerp(hi, s, hit);
        open -= hit;
        last = s;
        before = d;
    }
    for (int j = 0; j < 5; j++)
    {
        float mid = (lo + hi) * 0.5;
        float in_ = step(Behind(Inside(At + go * mid)), Away / (1 - mid));
        hi = lerp(hi, mid, in_);
        lo = lerp(mid, lo, in_);
    }
    float2 there = At + go * hi;
    float far = Away / (1 - hi);

    // Ripples smear it, most of all up and down, and more the further it is from
    // the water. So it is soft at its edges, where the ray only just finds it.
    float smear = 0.012 + Ripples * 0.09 * hi, wide = 0.4 + far * 0.1;
    float4 sum = 0;
    for (int k = 0; k < 5; k++)
    {
        float2 to = Inside(there + float2((k % 2) * 0.5 - 0.2, k * 0.5 - 1) * smear);
        float behind = Behind(to);
        float good = saturate((behind - Away) * 2 * calm + 0.5) * saturate(2 - abs(far - behind) / wide) * step(behind, sky);
        sum += float4(Pixel(to), 1) * good;
    }
    float thing = (1 - open) * Within(there) * saturate(sum.a * 0.2);
    float glance = 0.04 + 0.96 * pow(1 - saturate(dot(n, Eye)), 5);
    float wet = saturate(way * 5 * calm); // nothing where it only just covers the ground

    // First the sky, which is only a tint, so that the waves of the game stay
    // what one sees. Then things, which stand before the sky.
    float4 c = Lay(0, SkyAir(), saturate(glance * Sky * 0.5) * (1 - thing) * wet);
    c = Lay(c, sum.rgb / max(sum.a, 0.01), saturate((glance * 0.9 + 0.1) * Mirror * 0.8) * thing * wet);

    // Foam, broken by the ripples.
    float froth = saturate(1 - way / FoamWidth) * saturate(way * 12 * calm);
    froth *= saturate(0.55 + (wave.x + wave.y) * 0.9);
    c = Lay(c, 0.35 + light * 0.65, froth * Foam);

    // Sun or moon on the waves, in many small lights.
    float3 lamp = Sun();
    float3 up = normalize(float3(wave.x * 0.16, 1, wave.y * 0.16) + float3(Normal.x, 0, Normal.z) * 0.5);
    float3 back = reflect(-Eye, up);
    back.y = abs(back.y);
    float broad = 1 + wave.z * 3;
    float shine = pow(saturate(dot(back, Towards(lamp.xy))), 240 / broad) / broad * lamp.z;
    c.rgb += shine * Glitter * 0.8 * float3(1, 0.93, 0.78) * wet * saturate(0.2 + light);
    return Over(c.rgb, c.a);
}
