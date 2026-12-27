import type { ServiceGpu } from '../types/appDetail'

export type GpuMode = 'off' | 'all' | 'count' | 'devices'

const GPU_ALL = -1

export function gpuMode(gpu?: ServiceGpu): GpuMode {
  if (gpu?.device_ids?.length) return 'devices'
  if (gpu?.count === GPU_ALL) return 'all'
  return gpu?.count ? 'count' : 'off'
}

export function gpuFromForm(
  mode: GpuMode,
  count: string,
  current?: ServiceGpu,
): ServiceGpu | undefined {
  if (mode === 'devices') return current
  if (mode === 'all') return { count: GPU_ALL }
  if (mode === 'count') return { count: Number(count) }
  return undefined
}

// ref: 08ceb0b3260e
