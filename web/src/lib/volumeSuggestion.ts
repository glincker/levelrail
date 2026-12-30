// A volume name that passes the server's rule, derived from the mount path.
export function suggestVolumeName(path: string, taken: string[] = []): string {
  const last = path.split('/').filter(Boolean).at(-1) ?? ''
  const base =
    last
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^[^a-z]+|-+$/g, '') || 'data'
  let name = base
  for (let n = 2; taken.includes(name); n++) name = `${base}-${n}`
  return name
}

export function isMountPath(path: string): boolean {
  return path.length > 1 && path.startsWith('/')
}

// ref: 2afdc56a4955
