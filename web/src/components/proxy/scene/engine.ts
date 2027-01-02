// WebGL2 renderer for the proxy scene. Written by hand: a 3D library would
// weigh many times more than the whole scene.
import { fitCamera, makeCamera, type Fit, type Insets } from './camera'
import {
  ACCENT,
  focusOf,
  inboundFlow,
  outboundFlow,
  TONE,
  type LinkFlow,
  type SceneState,
} from './flow'
import {
  boxMesh,
  cloudMesh,
  cylinderMesh,
  LAND_H,
  LAND_W,
  landMap,
  tube,
  type Mesh,
} from './geometry'
import { LINK_IN, LINKS, type MeshName, type SceneLayout } from './layout'
import {
  add,
  clamp,
  multiply,
  normalize,
  ortho,
  scale,
  cross,
  viewMatrix,
  type Vec3,
} from './math'
import {
  CABLE_VERT,
  DEPTH_FRAG,
  FLOOR_FRAG,
  FLOOR_VERT,
  GLOW_FRAG,
  GLOW_VERT,
  PARTS_FRAG,
  PARTS_VERT,
} from './shaders'

const YAW = 0.24
const PITCH = 0.58
const SUN = normalize([-0.5, 0.85, 0.5])
const SHADOW_SIZE = 2048
const LAMPS = 20
const STRIDE = 64
const MAX_RATIO = 2
/** Slower than this on average and the scene gives up some resolution. */
const SLOW_MS = 24

type Place = (p: Vec3) => readonly [number, number]

export interface EngineOptions {
  onPlace: (place: Place) => void
  onFail: () => void
  /** Too slow even at low resolution, so the caller should stop the motion. */
  onTired: () => void
}

interface Program {
  use: () => void
  at: (name: string) => WebGLUniformLocation | null
}

function link(gl: WebGL2RenderingContext, vert: string, frag: string): Program {
  const program = gl.createProgram()
  for (const [type, source] of [
    [gl.VERTEX_SHADER, vert],
    [gl.FRAGMENT_SHADER, frag],
  ] as const) {
    const shader = gl.createShader(type)
    if (!shader) throw new Error('scene: no shader')
    gl.shaderSource(shader, source)
    gl.compileShader(shader)
    gl.attachShader(program, shader)
    gl.deleteShader(shader)
  }
  gl.linkProgram(program)
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
    const logs = (gl.getAttachedShaders(program) ?? [])
      .map((s) => gl.getShaderInfoLog(s))
      .join(' ')
    throw new Error(`scene: ${logs} ${gl.getProgramInfoLog(program)}`)
  }
  const seen = new Map<string, WebGLUniformLocation | null>()
  return {
    use: () => gl.useProgram(program),
    at: (name) => {
      if (!seen.has(name)) seen.set(name, gl.getUniformLocation(program, name))
      return seen.get(name) ?? null
    },
  }
}

const MESHES: Record<MeshName, () => Mesh> = {
  box: () => boxMesh(3),
  ball: () => boxMesh(14),
  cylinder: () => cylinderMesh(56, 4),
  cloud: () => cloudMesh(72, 40),
}
const MESH_NAMES = Object.keys(MESHES) as MeshName[]

export function createEngine(canvas: HTMLCanvasElement, opts: EngineOptions) {
  const context = canvas.getContext('webgl2', {
    alpha: true,
    antialias: true,
    premultipliedAlpha: true,
  })
  if (!context) throw new Error('scene: no WebGL2')
  const gl: WebGL2RenderingContext = context

  const parts = link(gl, PARTS_VERT, PARTS_FRAG)
  const cables = link(gl, CABLE_VERT, PARTS_FRAG)
  const partsDepth = link(gl, PARTS_VERT, DEPTH_FRAG)
  const cablesDepth = link(gl, CABLE_VERT, DEPTH_FRAG)
  const floor = link(gl, FLOOR_VERT, FLOOR_FRAG)
  const glow = link(gl, GLOW_VERT, GLOW_FRAG)

  const attr = (i: number, n: number, stride: number, at: number, div = 0) => {
    gl.enableVertexAttribArray(i)
    gl.vertexAttribPointer(i, n, gl.FLOAT, false, stride, at)
    gl.vertexAttribDivisor(i, div)
  }
  const upload = (data: Float32Array | Uint16Array, target: number) => {
    const buffer = gl.createBuffer()
    gl.bindBuffer(target, buffer)
    gl.bufferData(target, data, gl.STATIC_DRAW)
    return buffer
  }

  const models = MESH_NAMES.map((name) => {
    const mesh = MESHES[name]()
    const vao = gl.createVertexArray()
    gl.bindVertexArray(vao)
    upload(new Float32Array(mesh.vertices), gl.ARRAY_BUFFER)
    attr(0, 3, 24, 0)
    attr(1, 3, 24, 12)
    upload(mesh.indices, gl.ELEMENT_ARRAY_BUFFER)
    const instances = gl.createBuffer()
    gl.bindBuffer(gl.ARRAY_BUFFER, instances)
    for (let i = 0; i < 4; i++) attr(2 + i, 4, STRIDE, i * 16, 1)
    return { name, vao, instances, size: mesh.indices.length, count: 0 }
  })

  const cableVao = gl.createVertexArray()
  const cableVerts = gl.createBuffer()
  const cableIndex = gl.createBuffer()
  gl.bindVertexArray(cableVao)
  gl.bindBuffer(gl.ARRAY_BUFFER, cableVerts)
  attr(0, 3, 32, 0)
  attr(1, 3, 32, 12)
  attr(2, 2, 32, 24)
  gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, cableIndex)
  let cableSize = 0

  const quad = new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1])
  const floorVao = gl.createVertexArray()
  gl.bindVertexArray(floorVao)
  upload(
    quad.map((v) => v * 30),
    gl.ARRAY_BUFFER,
  )
  attr(0, 2, 8, 0)
  const glowVao = gl.createVertexArray()
  gl.bindVertexArray(glowVao)
  upload(quad, gl.ARRAY_BUFFER)
  attr(0, 2, 8, 0)
  const sprites = new Float32Array(LAMPS * 8)
  const spriteBuffer = gl.createBuffer()
  gl.bindBuffer(gl.ARRAY_BUFFER, spriteBuffer)
  gl.bufferData(gl.ARRAY_BUFFER, sprites.byteLength, gl.DYNAMIC_DRAW)
  attr(1, 4, 32, 0, 1)
  attr(2, 4, 32, 16, 1)
  gl.bindVertexArray(null)

  const texture = (unit: number, filter: number) => {
    const tex = gl.createTexture()
    gl.activeTexture(gl.TEXTURE0 + unit)
    gl.bindTexture(gl.TEXTURE_2D, tex)
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, filter)
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, filter)
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
    return tex
  }
  const shadowMap = texture(0, gl.NEAREST)
  gl.texStorage2D(
    gl.TEXTURE_2D,
    1,
    gl.DEPTH_COMPONENT24,
    SHADOW_SIZE,
    SHADOW_SIZE,
  )
  const shadowFrame = gl.createFramebuffer()
  gl.bindFramebuffer(gl.FRAMEBUFFER, shadowFrame)
  gl.framebufferTexture2D(
    gl.FRAMEBUFFER,
    gl.DEPTH_ATTACHMENT,
    gl.TEXTURE_2D,
    shadowMap,
    0,
  )
  gl.drawBuffers([gl.NONE])
  gl.bindFramebuffer(gl.FRAMEBUFFER, null)
  gl.pixelStorei(gl.UNPACK_ALIGNMENT, 1)
  texture(1, gl.LINEAR)
  gl.texImage2D(
    gl.TEXTURE_2D,
    0,
    gl.R8,
    LAND_W,
    LAND_H,
    0,
    gl.RED,
    gl.UNSIGNED_BYTE,
    landMap(),
  )
  texture(2, gl.LINEAR)
  gl.texImage2D(
    gl.TEXTURE_2D,
    0,
    gl.RGBA,
    1,
    1,
    0,
    gl.RGBA,
    gl.UNSIGNED_BYTE,
    new Uint8Array(4),
  )
  let hasBadge = false

  const lightForward = scale(SUN, -1)
  const lightRight = normalize(cross(lightForward, [0, 1, 0]))
  const lightProj = multiply(
    ortho(8.6, 1, 40),
    viewMatrix(add([-0.6, 0.5, 0], scale(SUN, 20)), {
      right: lightRight,
      up: cross(lightRight, lightForward),
      forward: lightForward,
    }),
  )

  let layout: SceneLayout | null = null
  let state: SceneState | null = null
  let fit: Fit | null = null
  let width = 0
  let height = 0
  let insets: Insets = { top: 0, right: 0, bottom: 0, left: 0 }
  let dark = true
  let running = false
  let shadowStale = true
  let frameId = 0
  let last = 0
  let time = 4
  let spin = 0.6
  let quality = 1
  let slow = 0
  let dead = false
  const aim = { x: 0, y: 0 }
  const look = { x: 0, y: 0 }

  const heads = new Float32Array(LINKS).map((_, i) => 20 + i * 0.83)
  const flows: (LinkFlow | undefined)[] = []
  const flowData = new Float32Array(32)
  const tone = new Float32Array(24)
  const dim = new Float32Array(8).fill(1)
  const feet = new Float32Array(28)
  const lampAt = new Float32Array(LAMPS * 4)
  const lampColor = new Float32Array(LAMPS * 3)
  let lamps = 0

  function setLayout(next: SceneLayout) {
    layout = next
    for (const model of models) {
      const mine = next.parts.filter((p) => p.mesh === model.name)
      model.count = mine.length
      gl.bindBuffer(gl.ARRAY_BUFFER, model.instances)
      gl.bufferData(
        gl.ARRAY_BUFFER,
        new Float32Array(
          mine.flatMap((p) => [
            ...p.at,
            p.radius,
            ...p.half,
            p.pattern,
            ...p.color,
            p.emit,
            p.metal,
            p.rough,
            p.group,
            0,
          ]),
        ),
        gl.STATIC_DRAW,
      )
    }
    const verts: number[] = []
    const index: number[] = []
    let base = 0
    for (const c of next.cables) {
      const part = tube(c.points, c.length, 0.05, c.link, base)
      for (const v of part.verts) verts.push(v)
      for (const v of part.index) index.push(v)
      base += part.count
    }
    gl.bindVertexArray(cableVao)
    gl.bindBuffer(gl.ARRAY_BUFFER, cableVerts)
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(verts), gl.STATIC_DRAW)
    gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, cableIndex)
    gl.bufferData(
      gl.ELEMENT_ARRAY_BUFFER,
      new Uint16Array(index),
      gl.STATIC_DRAW,
    )
    gl.bindVertexArray(null)
    cableSize = index.length
    next.feet.forEach((f, i) =>
      feet.set([f.at[0], f.at[2], f.half[0], f.half[2]], i * 4),
    )
    shadowStale = true
    refit()
  }

  function refit() {
    if (!layout || !width || !height) return
    fit = fitCamera(layout.bounds, YAW, PITCH, width, height, insets)
    invalidate()
  }

  /** Moves the animated values toward the current state; k = 1 jumps there. */
  function ease(k: number) {
    if (!state || !layout) return
    const groupTone = (g: number): Vec3 =>
      g < LINK_IN
        ? (flows[g]?.tone ?? TONE.unknown)
        : state?.proxyHealth === 'unknown'
          ? TONE.unknown
          : ACCENT
    for (let g = 0; g < LINKS; g++) {
      flows[g] = g < LINK_IN ? outboundFlow(state, g) : inboundFlow(state)
      const want = groupTone(g)
      const focus = g < LINK_IN ? focusOf(state, g) : 1
      dim[g] = (dim[g] ?? 1) + (focus - (dim[g] ?? 1)) * k
      for (let c = 0; c < 3; c++) {
        const now = tone[g * 3 + c] ?? 0
        tone[g * 3 + c] = now + ((want[c] ?? 0) - now) * k
      }
    }
  }

  /** Puts a light and a bead on the cables for every packet under way. */
  function packets() {
    lamps = 0
    flowData.fill(0)
    for (const c of layout?.cables ?? []) {
      const f = flows[c.link]
      if (!f) continue
      const focus = dim[c.link] ?? 1
      const head = heads[c.link] ?? 0
      flowData.set(
        [head, f.spacing, f.trail * focus, f.idle * focus],
        c.link * 4,
      )
      for (let d = head % f.spacing; d < c.length; d += f.spacing) {
        if (lamps >= LAMPS) return
        const along = d / c.length
        const fade =
          clamp(d * 4, 0, 1) *
          clamp((c.length * f.reach - d) * 2.4, 0, 1) *
          focus
        if (fade <= 0) continue
        const at = along * (c.points.length - 1)
        const i = Math.min(Math.floor(at), c.points.length - 2)
        const a = c.points[i] as Vec3
        const b = c.points[i + 1] as Vec3
        const t = at - i
        const p = [0, 1, 2].map(
          (k) => (a[k] ?? 0) + ((b[k] ?? 0) - (a[k] ?? 0)) * t,
        )
        const color = tone.subarray(c.link * 3, c.link * 3 + 3)
        const power = f.trail > 0.5 || f.reach < 1 ? fade : fade * 0.5
        lampAt.set([p[0] ?? 0, (p[1] ?? 0) + 0.09, p[2] ?? 0, power], lamps * 4)
        lampColor.set(color, lamps * 3)
        sprites.set(
          [p[0] ?? 0, p[1] ?? 0, p[2] ?? 0, 0.16 + 0.2 * power],
          lamps * 8,
        )
        sprites.set([...color, power > 0.9 ? 1 : power * 0.99], lamps * 8 + 4)
        lamps++
      }
    }
  }

  function drawSolids(partProgram: Program, cableProgram: Program) {
    partProgram.use()
    for (const model of models) {
      if (!model.count) continue
      gl.bindVertexArray(model.vao)
      gl.drawElementsInstanced(
        gl.TRIANGLES,
        model.size,
        gl.UNSIGNED_SHORT,
        0,
        model.count,
      )
    }
    cableProgram.use()
    gl.bindVertexArray(cableVao)
    gl.drawElements(gl.TRIANGLES, cableSize, gl.UNSIGNED_SHORT, 0)
  }

  function drawShadow() {
    gl.bindFramebuffer(gl.FRAMEBUFFER, shadowFrame)
    gl.viewport(0, 0, SHADOW_SIZE, SHADOW_SIZE)
    gl.clear(gl.DEPTH_BUFFER_BIT)
    for (const p of [partsDepth, cablesDepth]) {
      p.use()
      gl.uniformMatrix4fv(p.at('uViewProj'), false, lightProj)
      gl.uniform1f(p.at('uMirror'), 1)
    }
    drawSolids(partsDepth, cablesDepth)
    gl.bindFramebuffer(gl.FRAMEBUFFER, null)
    shadowStale = false
  }

  function drawGlow(mirror: number) {
    if (!lamps) return
    glow.use()
    gl.uniform1f(glow.at('uMirror'), mirror)
    gl.bindVertexArray(glowVao)
    gl.drawArraysInstanced(gl.TRIANGLE_STRIP, 0, 4, lamps)
  }

  function mirror(value: number) {
    for (const p of [parts, cables]) {
      p.use()
      gl.uniform1f(p.at('uMirror'), value)
    }
    drawSolids(parts, cables)
  }

  function draw() {
    if (!layout || !state || !fit) return
    // A still picture costs one frame, so it is always drawn sharp.
    const detail = running ? quality : 1
    const ratio = Math.min(window.devicePixelRatio || 1, MAX_RATIO) * detail
    const w = Math.max(1, Math.round(width * ratio))
    const h = Math.max(1, Math.round(height * ratio))
    if (canvas.width !== w || canvas.height !== h) {
      canvas.width = w
      canvas.height = h
    }
    gl.enable(gl.DEPTH_TEST)
    gl.depthMask(true)
    gl.disable(gl.BLEND)
    if (shadowStale) {
      // The map cannot be read while it is drawn to.
      gl.activeTexture(gl.TEXTURE0)
      gl.bindTexture(gl.TEXTURE_2D, null)
      drawShadow()
      gl.bindTexture(gl.TEXTURE_2D, shadowMap)
    }
    const camera = makeCamera(
      fit,
      YAW + look.x * 0.09,
      PITCH - look.y * 0.05,
      width,
      height,
    )
    packets()
    gl.bindBuffer(gl.ARRAY_BUFFER, spriteBuffer)
    gl.bufferSubData(gl.ARRAY_BUFFER, 0, sprites)

    gl.viewport(0, 0, w, h)
    gl.clearColor(0, 0, 0, 0)
    gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT)
    for (const p of [parts, cables, floor, glow]) {
      p.use()
      gl.uniformMatrix4fv(p.at('uViewProj'), false, camera.viewProj)
      gl.uniformMatrix4fv(p.at('uLightProj'), false, lightProj)
      gl.uniform3fv(p.at('uEye'), camera.eye)
      gl.uniform3fv(p.at('uSun'), SUN)
      gl.uniform3fv(p.at('uRight'), camera.right)
      gl.uniform3fv(p.at('uUp'), camera.up)
      gl.uniform1f(p.at('uLight'), dark ? 0 : 1)
      gl.uniform1f(p.at('uTime'), time)
      gl.uniform1f(p.at('uSpin'), spin)
      gl.uniform1f(p.at('uHasBadge'), hasBadge ? 1 : 0)
      gl.uniform2f(p.at('uView'), w, h)
      gl.uniform3fv(p.at('uTone'), tone)
      gl.uniform1fv(p.at('uDim'), dim)
      gl.uniform4fv(p.at('uFlow'), flowData)
      gl.uniform4fv(p.at('uLamp'), lampAt)
      gl.uniform3fv(p.at('uLampColor'), lampColor)
      gl.uniform1i(p.at('uLamps'), lamps)
      gl.uniform4fv(p.at('uFoot'), feet)
      gl.uniform1i(p.at('uFeet'), layout.feet.length)
      gl.uniform3f(p.at('uCentre'), -0.6, 0, 0.4)
      gl.uniform1i(p.at('uShadow'), 0)
      gl.uniform1i(p.at('uLand'), 1)
      gl.uniform1i(p.at('uBadge'), 2)
    }
    // Reflection first, then the floor over it, then the scene itself.
    mirror(-1)
    gl.clear(gl.DEPTH_BUFFER_BIT)
    gl.enable(gl.BLEND)
    gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA)
    gl.depthMask(false)
    drawGlow(-1)
    floor.use()
    gl.bindVertexArray(floorVao)
    gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4)
    gl.disable(gl.BLEND)
    gl.depthMask(true)
    mirror(1)
    gl.enable(gl.BLEND)
    gl.depthMask(false)
    drawGlow(1)
    gl.depthMask(true)
    gl.bindVertexArray(null)
    opts.onPlace(camera.place)
  }

  function tick(now: number) {
    frameId = 0
    if (dead) return
    const gap = now - last
    last = now
    if (running) {
      const dt = clamp(gap / 1000, 0, 0.05)
      time += dt
      spin -= dt * 0.11
      const k = 1 - Math.exp(-dt * 7)
      ease(k)
      for (let i = 0; i < LINKS; i++)
        heads[i] = (heads[i] ?? 0) + (flows[i]?.speed ?? 0) * dt
      look.x += (aim.x - look.x) * k * 0.6
      look.y += (aim.y - look.y) * k * 0.6
      // Long gaps are a hidden tab, not a slow machine.
      if (gap < 400) slow = gap > SLOW_MS ? slow + 1 : Math.max(0, slow - 2)
      if (slow > 30) {
        slow = 0
        if (quality > 0.5) quality *= 0.75
        else opts.onTired()
      }
    } else ease(1)
    draw()
    if (running) frameId = requestAnimationFrame(tick)
  }

  function invalidate() {
    if (!frameId && !dead) frameId = requestAnimationFrame(tick)
  }

  function lost(event: Event) {
    event.preventDefault()
    if (!dead) opts.onFail()
  }
  canvas.addEventListener('webglcontextlost', lost)

  return {
    setLayout,
    setState(next: SceneState) {
      const first = !state
      state = next
      if (first) ease(1)
      invalidate()
    },
    resize(w: number, h: number, next: Insets) {
      width = w
      height = h
      insets = next
      refit()
    },
    setDark(next: boolean) {
      dark = next
      invalidate()
    },
    setBadge(source: HTMLCanvasElement) {
      if (dead) return
      gl.activeTexture(gl.TEXTURE2)
      gl.pixelStorei(gl.UNPACK_FLIP_Y_WEBGL, true)
      gl.texImage2D(
        gl.TEXTURE_2D,
        0,
        gl.RGBA,
        gl.RGBA,
        gl.UNSIGNED_BYTE,
        source,
      )
      gl.pixelStorei(gl.UNPACK_FLIP_Y_WEBGL, false)
      gl.generateMipmap(gl.TEXTURE_2D)
      gl.texParameteri(
        gl.TEXTURE_2D,
        gl.TEXTURE_MIN_FILTER,
        gl.LINEAR_MIPMAP_LINEAR,
      )
      hasBadge = true
      invalidate()
    },
    /** Pointer position over the scene, -1 to 1 on both axes. */
    lookAt(x: number, y: number) {
      aim.x = x
      aim.y = y
    },
    run(next: boolean) {
      if (running === next) return
      running = next
      last = performance.now()
      invalidate()
    },
    dispose() {
      dead = true
      cancelAnimationFrame(frameId)
      canvas.removeEventListener('webglcontextlost', lost)
      gl.getExtension('WEBGL_lose_context')?.loseContext()
    },
  }
}

export type Engine = ReturnType<typeof createEngine>

// ref: a6175ca5965b
