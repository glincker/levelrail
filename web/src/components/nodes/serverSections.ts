export const SERVER_SECTIONS = [
  'placement',
  'drains',
  'maintenance',
  'updates',
  'history',
  'metrics',
] as const

export function serverSectionId(
  section: (typeof SERVER_SECTIONS)[number],
): string {
  return `server-${section}`
}

// ref: ff9150fedd4d
