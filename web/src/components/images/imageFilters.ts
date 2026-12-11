export const IMAGE_FILTERS = [
  'all',
  'platform',
  'other',
  'unused',
  'in_use',
] as const

export type ImageFilter = (typeof IMAGE_FILTERS)[number]

export function parseImageFilter(v: unknown): ImageFilter {
  return IMAGE_FILTERS.find((f) => f === v) ?? 'all'
}
