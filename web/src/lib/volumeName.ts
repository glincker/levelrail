/** A volume name suggested by the path's last segment. */
export function volumeNameFor(path: string, taken: string[]): string {
  const last = path.split('/').filter(Boolean).pop() ?? ''
  const base =
    last
      .toLowerCase()
      .replace(/[^a-z0-9-]+/g, '-')
      .replace(/^[^a-z]+|-+$/g, '') || 'data'
  let name = base
  for (let i = 2; taken.includes(name); i++) name = `${base}-${i}`
  return name
}

// ref: 2ff152fcf5c4
