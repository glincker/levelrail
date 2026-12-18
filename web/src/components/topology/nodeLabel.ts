// Card titles are tight; keep the part that tells siblings apart.
const LABEL_MAX = Number(import.meta.env.VITE_CANVAS_LABEL_MAX ?? 19)
const HEAD_SHARE = 0.45

export function middleEllipsis(label: string, max = LABEL_MAX): string {
  if (label.length <= max) return label
  // Hostnames differ at the front and share a long tail, so keep name and TLD.
  const dot = label.indexOf('.')
  const tld = label.slice(label.lastIndexOf('.') + 1)
  if (dot > 0 && dot < label.lastIndexOf('.')) {
    return `${label.slice(0, Math.min(dot, max - 1 - tld.length))}\u2026${tld}`
  }
  const keep = max - 1
  const head = Math.round(keep * HEAD_SHARE)
  return `${label.slice(0, head)}…${label.slice(label.length - (keep - head))}`
}
