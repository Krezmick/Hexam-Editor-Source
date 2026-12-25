// Realistic water: ripples, a view of the ground that fades with depth,
// reflections of the picture, the sun or the moon on the waves, and foam at the
// shore. It takes the place of the game's own water, in all levels.
// Only one shader for water runs, the last in the list.
static const float Ripples = 0.5;    // 0 to 2, Height of the ripples
static const float Scale = 1.0;      // 0.2 to 4, Size of the ripples
static const float Speed = 1.0;      // 0 to 3
static const float Murky = 0.35;     // 0.02 to 2, How soon the ground disappears
static const float Bend = 0.06;      // 0 to 0.2, How much the ripples bend what is below
static const float Mirror = 1.0;     // 0 to 1.5, Reflections
static const float Glitter = 1.0;    // 0 to 3, Sun and moon on the waves
static const float Foam = 0.4;       // 0 to 1, White at the shore
static const float FoamWidth = 0.35; // 0.05 to 2
static const float Tint = 1.0;       // 0 to 2, Colour of the water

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

float Grey(float3 c) { return dot(c, float3(0.3, 0.59, 0.11)); }

// 0 at the edge of the picture, 1 well inside
float Within(float2 at)
{
    float2 e = min(at, 1 - at);
    return saturate(min(e.x, e.y) * 8);
}

float4 water() : COLOR
{
    float2 along = ddx(Place.xz), across = ddy(Place.xz);
    float3 wave = Slope(Place.xz, sqrt(max(dot(along, along), dot(across, across))));
    float2 slope = wave.xy * 0.14 / (1 + Away * 0.045); // calmer far away
    float3 n = normalize(float3(slope.x, 1, slope.y) + float3(Normal.x, 0, Normal.z) * 0.3);
    float3 air = Air();
    float light = Grey(air);
    float calm = 1 / (1 + Away * 0.04); // the shore is less sharp far away

    // What is below, seen through the ripples. Nothing in front of the water.
    float straight = Behind(At) - Away;
    float room = saturate(straight * 0.7);
    float2 by = float2(dot(n, Right) - Right.y, Up.y - dot(n, Up)) * Bend * room;
    float2 at = Inside(At + by);
    float deep = Behind(at) - Away;
    float free = saturate(deep * 8 * calm);
    at = lerp(At, at, free);
    float way = max(lerp(straight, deep, free), 0) * Stretch;
    float3 below = Pixel(at);

    // Flat out it is a mirror, from above one looks into it.
    float glance = 0.03 + 0.97 * pow(1 - saturate(dot(n, Eye)), 5);
    float mirror = saturate(glance * Mirror) * saturate(way * 6 * calm);

    // What it reflects. In the picture the ray runs from here straight to the
    // place it would reach infinitely far away, and at the share s of that way it
    // is Away / (1 - s) from the eye. So a few steps lead along all of it, however
    // far the other shore is, up to the edge of the picture.
    float3 ray = reflect(-Eye, n);
    ray.y = abs(ray.y);
    float3 seen = SkyAir();
    if (mirror > 0.05) // looking for it costs the most, and from above there is hardly any
    {
        float ahead = step(0.02, dot(ray, Forward));
        float2 go = OnScreen(ray) - At;
        float2 out_ = (step(0, go) - At) / (abs(go) > 1e-5 ? go : 1e-5);
        float most = min(saturate(min(abs(out_.x), abs(out_.y))), 0.9995) * ahead;
        float open = 1, last = 0, lo = 0, hi = most, before = Away;
        for (int i = 1; i <= 7; i++)
        {
            float part = i / 14.0, s = most * part * (0.6 + 0.4 * part);
            float d = Away / (1 - s), z = Behind(Inside(At + go * s));
            // behind something now that it was in front of just before
            float hit = open * step(z, d) * step(before * 0.92 - 1, z);
            lo = lerp(lo, last, hit);
            hi = lerp(hi, s, hit);
            open -= hit;
            last = s;
            before = d;
        }
        if (open > 0.5) // the rest of the way only when nothing was there yet
        {
            for (int i2 = 8; i2 <= 14; i2++)
            {
                float part = i2 / 14.0, s = most * part * (0.6 + 0.4 * part);
                float d = Away / (1 - s), z = Behind(Inside(At + go * s));
                float hit = open * step(z, d) * step(before * 0.92 - 1, z);
                lo = lerp(lo, last, hit);
                hi = lerp(hi, s, hit);
                open -= hit;
                last = s;
                before = d;
            }
        }

        // Nothing in the way: the sky. Where it lies outside of the picture or behind
        // something, the colour that the sky has in general. A few places next to each
        // other count, or what stands before the sky would leave a sharp outline.
        float2 top = At + go * most;
        float4 heaven = 0;
        for (int l = 0; l < 4; l++)
        {
            float2 to = Inside(top + float2((l % 2) * 0.05 - 0.025, l * -0.033));
            heaven += float4(Pixel(to), 1) * step(Farthest() * 0.5, Behind(to));
        }
        seen = lerp(SkyAir(), heaven.rgb / max(heaven.a, 1), Within(Inside(top)) * heaven.a / 4 * ahead);

        if (open < 0.5)
        {
            for (int j = 0; j < 4; j++)
            {
                float mid = (lo + hi) * 0.5;
                float in_ = step(Behind(Inside(At + go * mid)), Away / (1 - mid));
                hi = lerp(hi, mid, in_);
                lo = lerp(mid, lo, in_);
            }
            float2 there = At + go * hi;
            float reach = Away / (1 - hi);

            // Ripples smear it, most of all up and down, and more the further it is from
            // the water. So it is soft at its edges, where the ray only just finds it.
            float smear = Ripples * 0.09 * hi, wide = 0.4 + reach * 0.1;
            float4 sum = 0;
            for (int k = 0; k < 5; k++)
            {
                float2 to = Inside(there + float2((k % 2) * 0.5 - 0.2, k * 0.5 - 1) * smear);
                float behind = Behind(to);
                float good = saturate((behind - Away) * 2 * calm + 0.5) * saturate(2 - abs(reach - behind) / wide);
                sum += float4(Pixel(to), 1) * good;
            }
            seen = lerp(seen, sum.rgb / max(sum.a, 0.01), Within(there) * sum.a * 0.17);
        }
        seen = lerp(SkyAir(), seen, saturate(mirror * 20 - 1)); // no edge where it begins
    }

    // The colour of the water takes its light from the whole picture.
    float3 own = Colour.rgb * Tint * (0.15 + light * 0.8);
    float clear = exp(-way * Murky);
    float3 c = lerp(own, below * lerp(1, 0.6 + Colour.rgb * 0.8, saturate(way)), clear);
    c = lerp(c, seen, mirror);

    // Sun or moon on the waves, wider where the fine waves are left out.
    float3 lamp = Sun();
    float shine = pow(saturate(dot(ray, Towards(lamp.xy))), 180 / (1 + wave.z * 4)) / (1 + wave.z * 2) * lamp.z;
    c += shine * Glitter * float3(1, 0.93, 0.78) * saturate(way * 4 * calm) * saturate(0.2 + light);

    float froth = saturate(1 - way / FoamWidth) * saturate(way * 12 * calm);
    froth *= saturate(0.55 + (slope.x + slope.y) * 6);
    c = lerp(c, 0.35 + light * 0.65, froth * Foam);
    return float4(saturate(c), 1);
}
