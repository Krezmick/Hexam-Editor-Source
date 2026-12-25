// Colours: brightness, contrast, strength and warmth of the whole picture.
static const float Brightness = 1.0; // 0.5 to 1.5
static const float Contrast = 1.1;   // 0.5 to 1.6
static const float Saturation = 1.2; // 0 to 2, Colour strength
static const float Warmth = 0.0;     // -1 to 1, Cold to warm

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float3 c = Pixel(uv) * Brightness;
    c = (c - 0.5) * Contrast + 0.5;
    float grey = dot(c, float3(0.299, 0.587, 0.114));
    c = grey + (c - grey) * Saturation;
    c *= float3(1 + 0.12 * Warmth, 1, 1 - 0.12 * Warmth);
    return float4(saturate(c), 1);
}
