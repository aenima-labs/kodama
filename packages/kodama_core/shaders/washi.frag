#include <flutter/runtime_effect.glsl>

// Dark washi on forest-deep. Static — no time uniform.
// uSize.xy is the paint box in logical pixels; uBase.rgb is the paper colour.
// uStyle.x selects the sheet: 0 smoke (warped mottle + drifting pools),
// 1 felt (fine, even cotton grain — the texture of a handmade sheet seen
// up close, no clouds, no fibres).
//
// Either way the mean luminance stays close to the base so the palette
// does not lighten.
uniform vec4 uSize;
uniform vec4 uBase;
uniform vec4 uStyle;

out vec4 fragColor;

float hash21(vec2 p) {
  vec3 p3 = fract(vec3(p.xyx) * 0.1031);
  p3 += dot(p3, p3.yzx + 33.33);
  return fract((p3.x + p3.y) * p3.z);
}

float valueNoise(vec2 p) {
  vec2 i = floor(p);
  vec2 f = fract(p);
  vec2 u = f * f * (3.0 - 2.0 * f);
  float a = hash21(i);
  float b = hash21(i + vec2(1.0, 0.0));
  float c = hash21(i + vec2(0.0, 1.0));
  float d = hash21(i + vec2(1.0, 1.0));
  return mix(mix(a, b, u.x), mix(c, d, u.x), u.y);
}

// Rotated octaves give the mottle its smoke-like curl.
float fbmCurl(vec2 p) {
  float v = 0.0;
  float a = 0.5;
  mat2 m = mat2(0.80, 0.60, -0.60, 0.80);
  for (int i = 0; i < 5; i++) {
    v += a * valueNoise(p);
    p = m * p * 2.07 + vec2(19.2, 7.4);
    a *= 0.5;
  }
  return v;
}

// Broad soft ridges in a stretched, warped field — the drifting pools of
// lighter tone that read as smoke or cloud in the sheet.
float pools(vec2 p, vec2 stretch, float angle, vec2 warp, float seedOff) {
  float ca = cos(angle);
  float sa = sin(angle);
  vec2 r = vec2(ca * p.x - sa * p.y, sa * p.x + ca * p.y);
  r = r * stretch + warp * 0.9 + seedOff;
  float n = valueNoise(r);
  float ridge = 1.0 - abs(n - 0.5) * 2.0;
  return smoothstep(0.72, 0.98, ridge);
}

// A short pulp fibre inside a sparse grid cell. It is soft, only a few
// pixels long, and very low contrast — an inclusion in the sheet, never a
// scratch drawn across it.
float pulpFibre(vec2 frag) {
  const float cellSize = 14.0;
  vec2 cell = floor(frag / cellSize);
  float chance = hash21(cell + 37.0);
  if (chance < 0.86) {
    return 0.0;
  }

  vec2 local = fract(frag / cellSize) - 0.5;
  vec2 centre = vec2(
    hash21(cell + 11.0),
    hash21(cell + 23.0)
  ) - 0.5;
  vec2 q = local - centre * 0.65;
  float angle = hash21(cell + 53.0) * 3.14159265;
  vec2 direction = vec2(cos(angle), sin(angle));
  float along = dot(q, direction);
  float across = dot(q, vec2(-direction.y, direction.x));
  float fibreLen = 0.16 + 0.10 * hash21(cell + 71.0);
  float thickness = 0.025 + 0.018 * hash21(cell + 89.0);
  float segment = (1.0 - smoothstep(thickness, thickness + 0.055, abs(across)))
                * (1.0 - smoothstep(fibreLen, fibreLen + 0.10, abs(along)));
  float polarity = hash21(cell + 101.0) > 0.42 ? 1.0 : -0.55;
  return segment * polarity;
}

vec3 felt(vec2 frag) {
  // Handmade paper is not embossed plastic. Its irregularity comes from
  // uneven pulp density at several quiet scales, fine tooth, and occasional
  // short fibres. There is no directional highlight.
  vec2 warp = vec2(
    valueNoise(frag * 0.010 + 4.0),
    valueNoise(frag * 0.012 + 19.0)
  ) - 0.5;
  float broadPulp = fbmCurl(frag * 0.020 + warp * 1.6 + 7.0) - 0.5;
  float clumpedPulp = valueNoise(frag * 0.065 + warp * 2.4 + 31.0) - 0.5;
  float tooth = valueNoise(frag * 0.32 + 13.0) - 0.5;
  float grain = hash21(frag * 0.91 + 47.0) - 0.5;
  float fibre = pulpFibre(frag);

  float lum = broadPulp * 0.13
            + clumpedPulp * 0.08
            + tooth * 0.055
            + grain * 0.025
            + fibre * 0.045
            - 0.006;
  vec3 col = uBase.rgb * (1.0 + lum);
  // Denser/lighter pulp carries a restrained warm cast.
  col += vec3(0.014, 0.009, 0.002) * max(broadPulp + fibre * 0.4, 0.0);
  return col;
}

void main() {
  vec2 frag = FlutterFragCoord().xy;
  vec2 size = max(uSize.xy, vec2(1.0));
  vec2 uv = frag / size;

  if (uStyle.x > 0.5) {
    vec3 fcol = felt(frag);
    vec2 fvc = uv - 0.5;
    fcol *= 1.0 - dot(fvc, fvc) * 0.10;
    fragColor = vec4(fcol, 1.0);
    return;
  }

  vec2 p = frag * 0.0042;
  vec2 warp = vec2(
    fbmCurl(p * 1.05 + vec2(4.1, 9.7)),
    fbmCurl(p * 1.12 + vec2(11.3, 2.8))
  ) - 0.5;
  vec2 q = p + warp * 1.3;

  // Cloud mottle, centred on zero.
  float blot = fbmCurl(q * 0.55 + vec2(0.4, 5.2)) - 0.5;
  float blot2 = fbmCurl(q * 1.7 + vec2(8.8, 1.1)) - 0.5;
  float mottle = blot * 0.7 + blot2 * 0.3;

  // Smoke pools at three shallow, unrelated angles.
  float s = 0.0;
  s += pools(q, vec2(0.16, 4.2), -0.22, warp.yx, 3.0);
  s += pools(q, vec2(0.13, 3.6),  0.31, warp,    17.0);
  s += pools(q, vec2(0.20, 5.0),  0.05, warp.xy * 0.6, 41.0);
  s = clamp(s, 0.0, 1.0);
  s *= 0.35 + 0.65 * valueNoise(q * 0.9 + vec2(2.3, 7.7));

  float grain = hash21(frag * 1.03) - 0.5;

  // Pools lift; mottle is centred; the sheet is pulled back down a touch
  // so the mean stays near the base.
  float lum = mottle * 0.11 + s * 0.085 + grain * 0.03 - 0.012;

  vec3 col = uBase.rgb * (1.0 + lum);
  col += vec3(0.020, 0.014, 0.004) * s;

  vec2 vc = uv - 0.5;
  col *= 1.0 - dot(vc, vc) * 0.10;

  fragColor = vec4(col, 1.0);
}
