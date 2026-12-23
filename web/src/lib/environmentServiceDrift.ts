import type { AppListEntry } from '../types/appDetail'

export interface DriftService {
  name: string
  image: string
  replicas: number
  envKeys: string[]
}

export interface ServiceDrift {
  key: string
  a?: DriftService
  b?: DriftService
  image: boolean
  replicas: boolean
  // Key names only, never values.
  envOnlyA: string[]
  envOnlyB: string[]
  drifted: boolean
}

// Apps in two environments are usually named "web-staging" and "web-prod",
// so the environment name is stripped to pair them up.
export function serviceKey(appName: string, envName: string): string {
  const n = appName.toLowerCase()
  const e = envName.toLowerCase()
  if (e === '') return n
  for (const sep of ['-', '_', '.']) {
    if (n.endsWith(sep + e)) return n.slice(0, n.length - e.length - 1)
    if (n.startsWith(e + sep)) return n.slice(e.length + 1)
  }
  return n
}

function toService(app: AppListEntry): DriftService {
  const keys = new Set([
    ...Object.keys(app.env ?? {}),
    ...(app.secret_env ?? []),
  ])
  return {
    name: app.name,
    image: app.image,
    replicas: app.replicas,
    envKeys: [...keys].sort(),
  }
}

export function computeServiceDrift(
  appsA: AppListEntry[],
  envNameA: string,
  appsB: AppListEntry[],
  envNameB: string,
): ServiceDrift[] {
  const mapA = new Map(
    appsA.map((app) => [serviceKey(app.name, envNameA), toService(app)]),
  )
  const mapB = new Map(
    appsB.map((app) => [serviceKey(app.name, envNameB), toService(app)]),
  )
  const keys = [...new Set([...mapA.keys(), ...mapB.keys()])].sort()
  return keys.map((key) => {
    const a = mapA.get(key)
    const b = mapB.get(key)
    const setA = new Set(a?.envKeys ?? [])
    const setB = new Set(b?.envKeys ?? [])
    const envOnlyA = (a?.envKeys ?? []).filter((k) => !setB.has(k))
    const envOnlyB = (b?.envKeys ?? []).filter((k) => !setA.has(k))
    const both = a !== undefined && b !== undefined
    const image = both && a.image !== b.image
    const replicas = both && a.replicas !== b.replicas
    return {
      key,
      a,
      b,
      image,
      replicas,
      envOnlyA: both ? envOnlyA : [],
      envOnlyB: both ? envOnlyB : [],
      drifted:
        !both ||
        image ||
        replicas ||
        envOnlyA.length > 0 ||
        envOnlyB.length > 0,
    }
  })
}

// ref: 4a0e74924059
