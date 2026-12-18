// Tailwind v4 emits every opacity-modifier colour twice: a static fallback rule and the same
// rule wrapped in @supports (color-mix). color-mix is baseline, so keep only the modern rule.
import type { Plugin } from 'vite'

const OPEN = '@supports (color:color-mix(in lab, red, red)){'

function propNames(decls: string): string {
  return decls
    .split(';')
    .map((d) => d.split(':')[0].trim())
    .filter(Boolean)
    .sort()
    .join(',')
}

export function foldColorMixFallback(css: string): string {
  let out = ''
  let i = 0
  while (i < css.length) {
    const at = css.indexOf(OPEN, i)
    if (at < 0) break
    // Balanced end of the @supports block.
    let depth = 1
    let j = at + OPEN.length
    while (j < css.length && depth > 0) {
      const ch = css[j++]
      if (ch === '{') depth++
      else if (ch === '}') depth--
    }
    const inner = css.slice(at + OPEN.length, j - 1)
    out += css.slice(i, at)
    // Drop the immediately preceding fallback rule when it sets the same properties.
    const prev = /(?:^|[}\n])([^{}@]+)\{([^{}]*)\}$/.exec(out)
    const cur = /^([^{}]+)\{([^{}]*)\}$/.exec(inner)
    if (
      prev &&
      cur &&
      prev[1] === cur[1] &&
      propNames(prev[2]) === propNames(cur[2])
    ) {
      out = out.slice(0, out.length - `${prev[1]}{${prev[2]}}`.length)
    }
    out += inner
    i = j
  }
  return out + css.slice(i)
}

export function foldColorMixFallbackPlugin(): Plugin {
  return {
    name: 'fold-color-mix-fallback',
    apply: 'build',
    enforce: 'post',
    generateBundle(_opts, bundle) {
      for (const item of Object.values(bundle)) {
        if (item.type === 'asset' && item.fileName.endsWith('.css')) {
          if (typeof item.source === 'string') {
            item.source = foldColorMixFallback(item.source)
          }
        }
      }
    },
  }
}
