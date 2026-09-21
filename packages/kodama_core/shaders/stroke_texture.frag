#include <flutter/runtime_effect.glsl>

// Coverage field for one ensō, sampled as a shader on the ribbon path.
// Polar, plant at angle 0. RGB is white — tint happens in Dart.
//
// The path is the silhouette. This field carves flying white *inside* it:
// long bristle channels along the stroke, loaded at the plant, opening
// toward the hairs and the lift. It is not a width warp.
uniform vec4 uBox;     // width, height, centre x, centre y (logical px)
uniform vec4 uStroke;  // radius, belly width, arc fraction, mottle 0..1
uniform vec4 uSeed;    // seed, unused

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

void main() {
  vec2 frag = FlutterFragCoord().xy;
  vec2 d = frag - uBox.zw;
  float radius = max(uStroke.x, 1.0);
  float width = max(uStroke.y, 1.0);
  float arc = clamp(uStroke.z, 0.05, 1.0);
  float mottle = clamp(uStroke.w, 0.0, 1.0);
  float seed = uSeed.x * 7.31;

  // Unwrapped: plant at 0, stroke in +angle. Do not fract().
  float turns = atan(d.y, d.x) / 6.2831853;
  float t = turns < 0.0 ? 0.0 : clamp(turns / arc, 0.0, 1.0);
  float alongU = max(turns, 0.0) * 6.2831853 * radius / width;
  float acrossU = (length(d) - radius) / width;
  float absAcross = abs(acrossU);

  float lift = smoothstep(0.58, 0.96, t);
  float edge = smoothstep(0.10, 0.46, absAcross);

  // Hairs: long along the stroke, a handful across the width.
  float coarse = valueNoise(vec2(alongU * 0.32, acrossU * 7.5) + seed);
  float fine = valueNoise(vec2(alongU * 0.85, acrossU * 15.0) + seed + 9.0);
  float hair = coarse * 0.62 + fine * 0.38;
  // Streaks start and stop instead of running the whole lap.
  float broken = valueNoise(vec2(alongU * 1.35, acrossU * 4.5) + seed + 19.0);
  hair = mix(hair, 1.0, 0.35 * (1.0 - smoothstep(0.28, 0.62, broken)));

  // Dry channels in the hair field — paper showing through the bristles.
  float channel = smoothstep(0.50, 0.18, hair);

  // Plant is loaded. Channels open on the hairs first, then through
  // the lift. The core of the belly stays mostly ink.
  float carve = channel * (0.38 + 0.32 * edge + 0.40 * lift);
  float wet = mix(1.0, 0.52, lift);
  float fill = 1.0 - smoothstep(0.92, 1.18, absAcross);
  float coverage = wet * (1.0 - carve) * fill;

  // Gold-leaf pooling: slight density, not holes.
  float pool = valueNoise(frag * 0.04 + seed + 31.0);
  coverage *= mix(1.0, 0.90 + 0.12 * pool, mottle * 0.35);

  fragColor = vec4(1.0, 1.0, 1.0, clamp(coverage, 0.0, 1.0));
}
