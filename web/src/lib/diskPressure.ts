import { POLICY_KEYS, settingNumber } from '../components/storage/policyChips'
import type { SystemStatus } from '../queries/systemStatus'
import type { RuntimeSetting } from '../types/runtimeSettings'

export type DiskPressureLevel = 'ok' | 'warning' | 'critical'

export interface DiskPressure {
  level: DiskPressureLevel
  freePercent: number
  freeBytes: number
  reclaimableBytes: number
}

function envPercent(raw: string | undefined, fallback: number): number {
  const n = Number(raw)
  return raw && Number.isFinite(n) && n > 0 && n < 100 ? n : fallback
}

// 10% free matches the server's node_disk_space default (90% used).
const WARN_FREE_PERCENT = envPercent(
  import.meta.env.VITE_DISK_WARN_FREE_PERCENT as string | undefined,
  10,
)
const CRITICAL_FREE_PERCENT = envPercent(
  import.meta.env.VITE_DISK_CRITICAL_FREE_PERCENT as string | undefined,
  5,
)

const MIB = 1024 * 1024

/** Live floors from the runtime settings; an unset one falls back. */
export interface DiskFloors {
  lowFreeBytes?: number
  criticalFreeBytes?: number
  lowPercent?: number
  criticalPercent?: number
}

export function diskFloors(settings: RuntimeSetting[] | undefined): DiskFloors {
  const read = (key: string, scale = 1) => {
    const n = settingNumber(settings, key)
    return n === null ? undefined : n * scale
  }
  return {
    lowFreeBytes: read(POLICY_KEYS.lowFreeMb, MIB),
    criticalFreeBytes: read(POLICY_KEYS.criticalFreeMb, MIB),
    lowPercent: read(POLICY_KEYS.lowFreePercent),
    criticalPercent: read(POLICY_KEYS.criticalFreePercent),
  }
}

// The worse of the size floor and the percent floor, so every surface agrees.
export function diskLevel(
  freeBytes: number,
  totalBytes: number,
  floors: DiskFloors = {},
): DiskPressureLevel {
  const freePercent = totalBytes > 0 ? (freeBytes / totalBytes) * 100 : 100
  const low = floors.lowPercent ?? WARN_FREE_PERCENT
  const critical = Math.min(
    floors.criticalPercent ?? CRITICAL_FREE_PERCENT,
    low,
  )
  if (freePercent < critical || freeBytes < (floors.criticalFreeBytes ?? 0)) {
    return 'critical'
  }
  if (freePercent < low || freeBytes < (floors.lowFreeBytes ?? 0)) {
    return 'warning'
  }
  return 'ok'
}

export function assessDiskPressure(
  status: Pick<
    SystemStatus,
    'data_dir_total_bytes' | 'data_dir_free_bytes' | 'docker_disk_usage'
  >,
  floors?: DiskFloors,
): DiskPressure | undefined {
  const total = status.data_dir_total_bytes
  const free = status.data_dir_free_bytes
  if (!total || free === undefined) {
    return undefined
  }
  const freePercent = (free / total) * 100
  const usage = status.docker_disk_usage
  const reclaimableBytes = usage
    ? usage.images_reclaimable_bytes +
      usage.containers_reclaimable_bytes +
      usage.volumes_reclaimable_bytes +
      usage.build_cache_reclaimable_bytes
    : 0
  const level = diskLevel(free, total, floors)
  return { level, freePercent, freeBytes: free, reclaimableBytes }
}
