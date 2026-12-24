type AppSizeId = 'small' | 'medium' | 'large'

export interface AppSize {
  id: AppSizeId
  memoryMiB: number
  cpus: number
}

export const DEFAULT_APP_SIZE: AppSize = {
  id: 'medium',
  memoryMiB: 512,
  cpus: 0.5,
}

/** Starting points for one app container. Every field stays editable. */
export const APP_SIZES: readonly AppSize[] = [
  { id: 'small', memoryMiB: 256, cpus: 0.25 },
  DEFAULT_APP_SIZE,
  { id: 'large', memoryMiB: 1024, cpus: 1 },
]
