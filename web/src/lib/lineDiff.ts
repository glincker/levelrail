export interface DiffLine {
  type: 'added' | 'removed'
  text: string
}

export interface ImageChange {
  service: string
  from?: string
  to?: string
}

// Bounds the comparison table (4 bytes a cell), built during render.
export const MAX_DIFF_CELLS = 4_000_000

/** lineDiff returns only the changed lines, in file order (longest common subsequence),
 * or null when the differing region is too large to compare. */
export function lineDiff(before: string, after: string): DiffLine[] | null {
  let a = splitLines(before)
  let b = splitLines(after)
  let start = 0
  while (start < a.length && start < b.length && a[start] === b[start]) start++
  let endA = a.length
  let endB = b.length
  while (endA > start && endB > start && a[endA - 1] === b[endB - 1]) {
    endA--
    endB--
  }
  a = a.slice(start, endA)
  b = b.slice(start, endB)
  if ((a.length + 1) * (b.length + 1) > MAX_DIFF_CELLS) return null
  const width = b.length + 1
  const lcs = new Uint32Array((a.length + 1) * width)
  const at = (i: number, j: number) => lcs[i * width + j] ?? 0
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      lcs[i * width + j] =
        a[i] === b[j]
          ? at(i + 1, j + 1) + 1
          : Math.max(at(i + 1, j), at(i, j + 1))
    }
  }
  const out: DiffLine[] = []
  let i = 0
  let j = 0
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) {
      i++
      j++
    } else if (
      j >= b.length ||
      (i < a.length && at(i + 1, j) >= at(i, j + 1))
    ) {
      out.push({ type: 'removed', text: a[i++] ?? '' })
    } else {
      out.push({ type: 'added', text: b[j++] ?? '' })
    }
  }
  return out
}

function splitLines(text: string): string[] {
  const trimmed = text.replace(/\n+$/, '')
  return trimmed === '' ? [] : trimmed.split('\n')
}

// Reads only block style `services:` entries, enough for a summary; no YAML parser ships here.
function composeImages(file: string): Map<string, string> {
  const images = new Map<string, string>()
  let inServices = false
  let indent = 0
  let keyIndent = 0
  let service = ''
  for (const line of file.split('\n')) {
    const body = line.trimStart()
    if (body === '' || body.startsWith('#')) continue
    const depth = line.length - body.length
    if (depth === 0) {
      inServices = /^["']?services["']?:\s*(#.*)?$/.test(body)
      indent = 0
      continue
    }
    if (!inServices) continue
    indent ||= depth
    if (depth === indent) {
      service = body.split(':')[0]?.replace(/["']/g, '') ?? ''
      keyIndent = 0
      continue
    }
    keyIndent ||= depth
    // Only the service's own key: a deeper `image:` is a label, variable or extension.
    if (depth === keyIndent) {
      const image = /^["']?image["']?:\s*["']?([^"'\s#]+)/.exec(body)?.[1]
      if (image) images.set(service, image)
    }
  }
  return images
}

export function imageChanges(before: string, after: string): ImageChange[] {
  const from = composeImages(before)
  const to = composeImages(after)
  return [...new Set([...from.keys(), ...to.keys()])]
    .filter((service) => from.get(service) !== to.get(service))
    .map((service) => ({
      service,
      from: from.get(service),
      to: to.get(service),
    }))
}

// ref: 8fc72a6ef518
