// Your own shader. It is run for every pixel of the finished picture.
//   uv          place on the screen, 0 to 1
//   Pixel(uv)   colour of the picture at that place
//   Size        width, height, 1 / width, 1 / height
//   Time.x      seconds, for things that move
// A line with "// low to high" behind the number gets a slider.
static const float Amount = 1.0; // 0 to 1

float4 main(float2 uv : TEXCOORD0) : COLOR
{
    float3 c = Pixel(uv);
    float grey = dot(c, float3(0.299, 0.587, 0.114));
    return float4(lerp(c, grey.xxx, Amount), 1);
}
