// GLSL for the proxy scene. One lit material covers every part: metal and
// roughness under a studio of soft boxes, soft shadows and light from packets.
export const PARTS_VERT = `#version 300 es
layout(location=0) in vec3 aCorner;
layout(location=1) in vec3 aNormal;
layout(location=2) in vec4 iAt;    // centre, edge radius
layout(location=3) in vec4 iHalf;  // half size, pattern
layout(location=4) in vec4 iColor; // colour, emission
layout(location=5) in vec4 iMat;   // metal, rough, group
uniform mat4 uViewProj;
uniform float uMirror;
centroid out vec3 vPos; centroid out vec3 vNormal; centroid out vec3 vLocal;
flat out vec4 vColor; flat out vec4 vMat; flat out vec3 vHalf;
void main() {
  vec3 local = aCorner * (iHalf.xyz - iAt.w) + aNormal * iAt.w;
  vec3 pos = local + iAt.xyz;
  vPos = pos; vNormal = aNormal; vLocal = local;
  vColor = iColor; vMat = vec4(iMat.xyz, iHalf.w); vHalf = iHalf.xyz;
  pos.y *= uMirror;
  gl_Position = uViewProj * vec4(pos, 1.0);
}`

export const CABLE_VERT = `#version 300 es
layout(location=0) in vec3 aPos;
layout(location=1) in vec3 aNormal;
layout(location=2) in vec2 aAlong; // distance, link
uniform mat4 uViewProj;
uniform float uMirror;
centroid out vec3 vPos; centroid out vec3 vNormal; centroid out vec3 vLocal;
flat out vec4 vColor; flat out vec4 vMat; flat out vec3 vHalf;
void main() {
  vPos = aPos; vNormal = aNormal; vLocal = vec3(aAlong.x, 0.0, 0.0);
  vColor = vec4(0.05, 0.055, 0.065, 0.0);
  vMat = vec4(0.0, 0.32, aAlong.y, 10.0); vHalf = vec3(1.0);
  gl_Position = uViewProj * vec4(aPos.x, aPos.y * uMirror, aPos.z, 1.0);
}`

export const DEPTH_FRAG = `#version 300 es
precision mediump float;
void main() {}`

const COMMON = `#version 300 es
precision highp float;
precision highp sampler2D;
uniform mat4 uLightProj;
uniform sampler2D uShadow;
uniform vec3 uEye, uSun;
uniform float uLight;       // 1 in the light theme, 0 in the dark ones
uniform float uTime;
uniform vec3 uTone[8];      // health colour per group
uniform float uDim[8];      // 1 is in focus, lower steps back
uniform vec4 uLamp[20];     // packet position, strength
uniform vec3 uLampColor[20];
uniform int uLamps;
uniform vec2 uView;         // canvas size in pixels

const float GOLDEN = 2.39996;
float noise(vec2 p) {
  return fract(52.9829189 * fract(dot(p, vec2(0.06711056, 0.00583715))));
}
// Sharp where the object touches, softer as the gap to the blocker grows.
float shadow(vec3 pos, float slope) {
  vec4 q = uLightProj * vec4(pos, 1.0);
  vec3 s = q.xyz * 0.5 + 0.5;
  if (s.x < 0.0 || s.y < 0.0 || s.x > 1.0 || s.y > 1.0) return 1.0;
  float z = s.z - 0.0012 - 0.003 * slope;
  float turn = noise(gl_FragCoord.xy) * 6.2831853;
  float blockers = 0.0, depth = 0.0;
  for (int i = 0; i < 8; i++) {
    float r = sqrt((float(i) + 0.5) / 8.0) * 0.022;
    float a = float(i) * GOLDEN + turn;
    float d = texture(uShadow, s.xy + r * vec2(cos(a), sin(a))).r;
    if (d < z) { blockers += 1.0; depth += d; }
  }
  if (blockers < 0.5) return 1.0;
  float wide = clamp((z - depth / blockers) * 0.16, 0.0012, 0.02);
  float lit = 0.0;
  for (int i = 0; i < 16; i++) {
    float r = sqrt((float(i) + 0.5) / 16.0) * wide;
    float a = float(i) * GOLDEN + turn;
    lit += step(z, texture(uShadow, s.xy + r * vec2(cos(a), sin(a))).r);
  }
  return lit / 16.0;
}
vec3 display(vec3 c) {
  c = (c * (2.51 * c + 0.03)) / (c * (2.43 * c + 0.59) + 0.14);
  return pow(clamp(c, 0.0, 1.0), vec3(1.0 / 2.2));
}
// Everything dissolves before the canvas ends, so no edge is ever seen.
float frame() {
  vec2 e = min(gl_FragCoord.xy, uView - gl_FragCoord.xy) / uView;
  return smoothstep(0.0, 0.09, e.x) * smoothstep(0.0, 0.07, e.y);
}
`

export const PARTS_FRAG = `${COMMON}
centroid in vec3 vPos; centroid in vec3 vNormal; centroid in vec3 vLocal;
flat in vec4 vColor; flat in vec4 vMat; flat in vec3 vHalf;
uniform float uMirror;
uniform sampler2D uLand, uBadge;
uniform float uHasBadge, uSpin;
uniform vec4 uFlow[8];      // head distance, packet spacing, glow, idle glow
out vec4 outColor;

float softBox(vec2 p, vec2 c, vec2 h, float s) {
  vec2 d = smoothstep(h + s, h - s, abs(p - c));
  return d.x * d.y;
}
// A photo studio: one large panel above, tall strips left, right and behind.
vec3 studio(vec3 d, float rough) {
  float s = 0.05 + rough * 0.95;
  float up = d.y * 0.5 + 0.5;
  vec3 low = mix(vec3(0.018, 0.021, 0.027), vec3(0.42, 0.43, 0.45), uLight);
  vec3 mid = mix(vec3(0.07, 0.08, 0.1), vec3(0.62, 0.65, 0.7), uLight);
  vec3 top = mix(vec3(0.1, 0.12, 0.15), vec3(0.85, 0.88, 0.93), uLight);
  vec3 c = mix(mix(low, mid, smoothstep(0.1, 0.52, up)), top, smoothstep(0.5, 1.0, up));
  float fade = 1.0 / (1.0 + rough * 1.7);
  if (d.y > 0.02) {
    vec2 p = d.xz / d.y;
    c += softBox(p, vec2(-0.2, -1.05), vec2(1.0, 0.42), s) * vec3(4.2, 4.35, 4.6) * fade;
  }
  if (d.x < -0.02) {
    vec2 p = vec2(d.z, d.y) / -d.x;
    c += softBox(p, vec2(0.15, 0.55), vec2(0.28, 0.8), s) * vec3(2.2, 2.8, 3.4) * fade;
  }
  if (d.x > 0.02) {
    vec2 p = vec2(d.z, d.y) / d.x;
    c += softBox(p, vec2(0.55, 0.5), vec2(0.32, 0.7), s) * vec3(2.6, 2.5, 2.3) * fade;
  }
  if (d.z > 0.02) {
    vec2 p = d.xy / d.z;
    c += softBox(p, vec2(0.0, 1.05), vec2(1.7, 0.2), s) * vec3(1.9, 2.0, 2.2) * fade;
  }
  return c;
}

float line(float v, float at, float w) {
  float f = fwidth(v) + 1e-5;
  return smoothstep(w + f, w - f, abs(v - at));
}
float rect(vec2 p, vec2 c, vec2 h) {
  vec2 f = fwidth(p) + 1e-5;
  vec2 d = smoothstep(h + f, h - f, abs(p - c));
  return d.x * d.y;
}

void main() {
  int group = int(vMat.z + 0.5);
  int pattern = int(vMat.w + 0.5);
  float focus = pattern == 10 ? 1.0 : uDim[group];
  vec3 n = normalize(vNormal);
  vec3 v = normalize(uEye - vPos);
  vec3 base = vColor.rgb;
  float metal = vMat.x, rough = vMat.y, cavity = 1.0;
  vec3 glow = vec3(0.0);
  vec2 q = vLocal.xy / vHalf.xy;

  if (pattern == 1) {
    // Punched holes in a staggered grid.
    vec2 p = vLocal.xy / 0.046;
    p.x += 0.5 * mod(floor(p.y), 2.0);
    float d = length(fract(p) - 0.5);
    float f = fwidth(vLocal.x / 0.046);
    float hole = mix(smoothstep(0.34 + f, 0.34 - f, d), 0.36, smoothstep(0.3, 0.9, f));
    base = mix(vec3(0.17, 0.18, 0.2), vec3(0.004), hole);
    cavity = 1.0 - hole * 0.92;
  } else if (pattern == 2) {
    float lat = asin(clamp(n.y, -1.0, 1.0));
    float lon = atan(n.x, n.z) + uSpin;
    float rows = 62.0;
    float row = floor((lat / 3.14159 + 0.5) * rows);
    float rowLat = ((row + 0.5) / rows - 0.5) * 3.14159;
    float cols = max(1.0, floor(rows * 2.0 * cos(rowLat)));
    float turn = fract(lon / 6.2831853 + 0.5);
    float col = floor(turn * cols);
    vec2 cell = vec2((col + 0.5) / cols, (row + 0.5) / rows);
    float land = smoothstep(0.35, 0.6, texture(uLand, cell).r);
    vec2 off = vec2((fract(turn * cols) - 0.5) , fract((lat / 3.14159 + 0.5) * rows) - 0.5);
    float f = clamp(fwidth(lat) * rows / 3.14159, 0.02, 0.5);
    float dotMask = smoothstep(0.36 + f, 0.36 - f, length(off)) * land;
    float smoothLand = smoothstep(0.3, 0.62, texture(uLand, vec2(turn, lat / 3.14159 + 0.5)).r);
    base = mix(base, vec3(0.03, 0.12, 0.17), smoothLand * 0.8);
    base = mix(base, vec3(0.5, 0.85, 0.95), dotMask);
    rough = mix(rough, 0.5, dotMask);
    float facing = max(dot(n, v), 0.0);
    glow = vec3(0.1, 0.55, 0.8) * (dotMask * 0.5 + pow(1.0 - facing, 3.2) * 1.5);
  } else if (pattern == 3) {
    glow = uTone[group] * vColor.a;
    base = uTone[group] * 0.25;
  } else if (pattern == 4 && vNormal.z > 0.9) {
    // A plain page: title bar, picture, heading and text.
    vec3 tone = uTone[group];
    float bar = step(0.78, q.y);
    vec3 c = mix(vec3(0.93, 0.945, 0.96), vec3(0.8, 0.825, 0.85), bar);
    vec2 p = vLocal.xy;
    for (int i = 0; i < 3; i++) {
      float f = fwidth(p.x) + 1e-5;
      float d = length(p - vec2(-0.73 + float(i) * 0.07, 0.5));
      vec3 k = i == 0 ? vec3(0.95, 0.35, 0.3) : i == 1 ? vec3(0.95, 0.7, 0.2) : vec3(0.3, 0.75, 0.4);
      c = mix(c, k, smoothstep(0.022 + f, 0.022 - f, d));
    }
    c = mix(c, vec3(0.97), rect(p, vec2(0.14, 0.5), vec2(0.52, 0.033)));
    float art = rect(p, vec2(-0.37, 0.05), vec2(0.35, 0.28));
    c = mix(c, mix(tone * 0.75, vec3(0.1, 0.4, 0.6), q.x * 0.5 + 0.6), art);
    c = mix(c, vec3(0.16, 0.18, 0.22), rect(p, vec2(0.34, 0.26), vec2(0.27, 0.042)));
    for (int i = 0; i < 4; i++)
      c = mix(c, vec3(0.66, 0.69, 0.73), rect(p, vec2(0.34 - float(i % 2) * 0.04, 0.13 - float(i) * 0.085), vec2(0.27 - float(i % 2) * 0.04, 0.02)));
    for (int i = 0; i < 3; i++)
      c = mix(c, vec3(0.84, 0.865, 0.89), rect(p, vec2(-0.49 + float(i) * 0.49, -0.4), vec2(0.215, 0.095)));
    base = c * c * 0.75;
    glow = base * mix(0.42, 0.12, uLight);
  } else if (pattern == 5 && vNormal.z > 0.9) {
    // A dashboard: side rail, tiles, a live line and bars.
    vec3 tone = uTone[group];
    vec2 p = vLocal.xy;
    vec3 c = vec3(0.012, 0.018, 0.026);
    c += rect(p, vec2(-0.73, 0.0), vec2(0.085, 0.44)) * vec3(0.02, 0.028, 0.038);
    for (int i = 0; i < 4; i++)
      c += rect(p, vec2(-0.73, 0.33 - float(i) * 0.12), vec2(0.045, 0.02)) * (i == 0 ? tone * 0.8 : vec3(0.09, 0.11, 0.14));
    for (int i = 0; i < 3; i++) {
      vec2 at = vec2(-0.38 + float(i) * 0.48, 0.32);
      c += rect(p, at, vec2(0.21, 0.1)) * vec3(0.03, 0.042, 0.056);
      c += rect(p, at + vec2(-0.08, 0.025), vec2(0.09, 0.022)) * (i == 0 ? tone : vec3(0.35, 0.42, 0.5));
    }
    c += rect(p, vec2(-0.1, -0.13), vec2(0.5, 0.29)) * vec3(0.022, 0.032, 0.044);
    float wave = -0.13 + 0.07 * sin(p.x * 9.0 - uTime * 0.9) + 0.05 * sin(p.x * 21.0 + 1.0 - uTime * 1.4);
    float inside = rect(p, vec2(-0.1, -0.13), vec2(0.46, 0.25));
    c += inside * line(p.y, wave, 0.009) * vec3(0.15, 0.75, 1.0);
    c += inside * step(p.y, wave) * vec3(0.01, 0.07, 0.1);
    for (int i = 0; i < 5; i++) {
      float h = 0.06 + 0.1 * (0.5 + 0.5 * sin(float(i) * 2.4 + uTime * 0.5));
      c += rect(p, vec2(0.48 + float(i) * 0.07, -0.4 + h), vec2(0.02, h)) * tone * 0.7;
    }
    glow = c * 1.5; base = vec3(0.008);
  } else if (pattern == 6) {
    // Requests crossing the appliance, seen through a thin light strip.
    float x = q.x * 0.5 + 0.5;
    float run = pow(1.0 - fract(x * -2.0 + uTime * 0.55), 7.0) + pow(1.0 - fract(x * -3.0 + uTime * 0.83 + 0.4), 11.0) * 0.6;
    glow = uTone[group] * (0.5 + run * 2.2) * vColor.a;
    base = vec3(0.01);
  } else if (pattern == 7 && vNormal.y > 0.9 && uHasBadge > 0.5) {
    vec2 p = vec2(vLocal.x / vHalf.x, -vLocal.z / vHalf.z);
    vec4 k = texture(uBadge, p * 0.5 + 0.5);
    base = mix(base, k.rgb * k.rgb, k.a);
  } else if (pattern == 8 && vNormal.y > 0.9) {
    float grain = noise(vec2(floor(vLocal.z * 420.0), 3.0)) - 0.5;
    rough += grain * 0.07 * smoothstep(0.02, 0.003, fwidth(vLocal.z));
  } else if (pattern == 10) {
    // A light fibre: the core brightens under each packet and trails behind.
    vec4 flow = uFlow[group];
    vec3 tone = uTone[group];
    focus = uDim[group];
    float core = pow(max(dot(n, v), 0.0), 1.6);
    float trail = 0.0;
    if (flow.z > 0.0) {
      float back = mod(flow.x - vLocal.x, flow.y);
      float ahead = flow.y - back;
      trail = exp(-back * 2.6) + exp(-ahead * 14.0);
    }
    glow = tone * core * (flow.w + trail * flow.z);
    base = mix(base, tone * 0.3, 0.35);
  }

  // Thin bevels turn a lot within one pixel: widen their highlight to match.
  vec3 nx = dFdx(vNormal), ny = dFdy(vNormal);
  rough = sqrt(min(rough * rough + min(0.6 * (dot(nx, nx) + dot(ny, ny)), 0.3), 1.0));

  vec3 f0 = mix(vec3(0.045), base, metal);
  vec3 body = base * (1.0 - metal);
  float nv = max(dot(n, v), 0.02);
  float nl = max(dot(n, uSun), 0.0);
  float lit = nl > 0.0 ? shadow(vPos + n * 0.02, 1.0 - nl) : 0.0;
  // Parts close to the floor or under an overhang see less of the studio.
  float ao = mix(0.35, 1.0, smoothstep(0.0, 0.55, vPos.y + max(n.y, 0.0) * 0.5)) * cavity;
  ao *= 0.72 + 0.28 * lit;

  vec3 h = normalize(v + uSun);
  float a = rough * rough, a2 = a * a;
  float nh = max(dot(n, h), 0.0);
  float dd = nh * nh * (a2 - 1.0) + 1.0;
  float k = (rough + 1.0) * (rough + 1.0) * 0.125;
  float spec = a2 / (3.14159 * dd * dd) / (4.0 * mix(nl, 1.0, k) * mix(nv, 1.0, k));
  vec3 fh = f0 + (1.0 - f0) * pow(1.0 - max(dot(v, h), 0.0), 5.0);
  vec3 sun = mix(vec3(2.5, 2.45, 2.35), vec3(2.9, 2.85, 2.75), uLight) * nl * lit;
  vec3 color = (body / 3.14159 * 2.4 + min(spec, 24.0) * fh) * sun;

  vec3 sky = mix(vec3(0.09, 0.1, 0.13), vec3(0.72, 0.76, 0.82), uLight);
  vec3 ground = mix(vec3(0.03, 0.033, 0.04), vec3(0.5, 0.5, 0.51), uLight);
  color += body * mix(ground, sky, n.y * 0.5 + 0.5) * 1.25 * ao;
  vec4 r = rough * vec4(-1.0, -0.0275, -0.572, 0.022) + vec4(1.0, 0.0425, 1.04, -0.04);
  float g = min(r.x * r.x, exp2(-9.28 * nv)) * r.x + r.y;
  vec2 split = vec2(-1.04, 1.04) * g + r.zw;
  color += studio(reflect(-v, n), rough) * (f0 * split.x + split.y) * ao;

  for (int i = 0; i < uLamps; i++) {
    vec3 to = uLamp[i].xyz - vPos;
    float d2 = dot(to, to);
    float fall = uLamp[i].w * max(dot(n, to) / sqrt(d2 + 1e-4), 0.0) / (1.0 + d2 * 14.0);
    color += uLampColor[i] * fall * (body + f0 * 0.7) * 1.6;
  }
  color = display(color + glow);
  float luma = dot(color, vec3(0.3, 0.6, 0.1));
  vec3 rest = mix(vec3(luma) * 0.75 + 0.02, mix(vec3(luma), vec3(0.93), 0.55), uLight);
  color = mix(rest, color, focus);
  // A stand-in is see-through, like a place kept free.
  float alpha = frame() * mix(mix(0.5, 0.55, uLight), 1.0, smoothstep(0.0, 0.3, focus));
  if (uMirror < 0.0) {
    // Polished floor: strongest at the contact line and gone within a unit.
    float fres = 0.1 + 0.9 * pow(1.0 - abs(v.y), 3.0);
    alpha *= exp(-vPos.y * 1.5) * fres * mix(0.62, 0.4, uLight);
  }
  outColor = vec4(color * alpha, alpha);
}`

export const FLOOR_VERT = `#version 300 es
layout(location=0) in vec2 aPos;
uniform mat4 uViewProj;
out vec3 vPos;
void main() {
  vPos = vec3(aPos.x, 0.0, aPos.y);
  gl_Position = uViewProj * vec4(vPos, 1.0);
}`

export const FLOOR_FRAG = `${COMMON}
in vec3 vPos;
uniform vec4 uFoot[7];
uniform vec3 uCentre;
uniform int uFeet;
out vec4 outColor;
void main() {
  float lit = shadow(vPos, 0.0);
  float contact = 1.0;
  vec3 spill = vec3(0.0);
  for (int i = 0; i < uFeet; i++) {
    vec2 d = max(abs(vPos.xz - uFoot[i].xy) - uFoot[i].zw, 0.0);
    float gap = length(d);
    int g = i == 0 ? 5 : i == 1 ? 4 : i - 2;
    contact *= 1.0 - 0.6 * exp(-gap * 5.0);
    if (i != 1) spill += uTone[g] * exp(-gap * 3.6) * 0.34 * uDim[g];
  }
  for (int i = 0; i < uLamps; i++) {
    vec3 to = uLamp[i].xyz - vPos;
    spill += uLampColor[i] * uLamp[i].w * 0.3 / (1.0 + dot(to, to) * 22.0);
  }
  // A pool of light on the floor; the page shows through everywhere else.
  float pool = exp(-dot((vPos - uCentre).xz * vec2(0.17, 0.26), (vPos - uCentre).xz * vec2(0.17, 0.26)) * 2.2);
  float dark = 1.0 - (1.0 - (1.0 - lit) * mix(0.62, 0.34, uLight)) * mix(0.25 + 0.75 * contact, contact, 0.55);
  float shade = clamp(dark * mix(0.95, 0.62, uLight), 0.0, 0.9);
  float a = frame();
  vec3 wash = mix(vec3(0.5, 0.58, 0.7) * 0.15, vec3(1.0) * 0.35, uLight) * pool * (1.0 - shade);
  float washA = mix(0.1, 0.35, uLight) * pool * (1.0 - shade);
  vec3 tint = vec3(0.05, 0.07, 0.11) * shade * uLight;
  float glowA = mix(0.0, 0.5, uLight) * clamp(max(spill.r, max(spill.g, spill.b)), 0.0, 1.0);
  outColor = vec4(wash + tint + spill, clamp(shade + washA + glowA, 0.0, 1.0)) * a;
}`

export const GLOW_VERT = `#version 300 es
layout(location=0) in vec2 aPos;
layout(location=1) in vec4 iAt;
layout(location=2) in vec4 iColor;
uniform mat4 uViewProj;
uniform vec3 uRight, uUp;
uniform float uMirror;
out vec2 vUv; flat out vec4 vColor;
void main() {
  vUv = aPos; vColor = iColor;
  vec3 c = vec3(iAt.x, iAt.y * uMirror, iAt.z);
  gl_Position = uViewProj * vec4(c + (uRight * aPos.x + uUp * aPos.y) * iAt.w, 1.0);
}`

export const GLOW_FRAG = `${COMMON}
in vec2 vUv; flat in vec4 vColor;
uniform float uMirror;
out vec4 outColor;
void main() {
  float d = length(vUv);
  float halo = pow(max(1.0 - d, 0.0), 2.6);
  // colour.a above 1 marks a packet: it gets a white hot core.
  float core = step(1.0, vColor.a) * smoothstep(0.2, 0.1, d);
  vec3 c = vColor.rgb * halo * min(vColor.a, 1.0) * mix(0.85, 0.5, uLight) + mix(vec3(1.0), vColor.rgb, 0.12) * core;
  float alpha = max(core, halo * mix(0.0, 0.6, uLight) * min(vColor.a, 1.0));
  outColor = vec4(c, alpha) * frame() * (uMirror < 0.0 ? 0.3 : 1.0);
}`

// ref: 7e35db3f08ea
