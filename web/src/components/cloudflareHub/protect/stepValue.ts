// The plan API sends text for most steps and an object for access rules.
export function stepValue(v: unknown): string {
  if (v === null || v === undefined) return ''
  if (typeof v === 'string') return v
  if (typeof v !== 'object') return `${v as number | boolean}`
  return Object.values(v).flat().map(stepValue).filter(Boolean).join(', ')
}

// ref: ec86a17fbfb3
