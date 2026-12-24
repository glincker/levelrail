import path from 'node:path'
import { readdirSync } from 'node:fs'
import type { Plugin } from 'vite'

// Mermaid 12 defaults to ELK, which alone embeds 0.8 MB. Point its lazy loader
// at the dagre renderer (mermaid's own fallback) so elkjs is never bundled.
export function mermaidDagreLayoutPlugin(): Plugin {
  return {
    name: 'mermaid-dagre-layout',
    apply: 'build',
    enforce: 'pre',
    resolveId(source, importer) {
      if (!importer || !/^\.\/elk-[A-Z0-9]+\.mjs$/.test(source)) return null
      const dir = path.dirname(importer)
      const dagre = readdirSync(dir).find((f) =>
        /^dagre-[A-Z0-9]+\.mjs$/.test(f),
      )
      return dagre ? path.join(dir, dagre) : null
    },
  }
}
