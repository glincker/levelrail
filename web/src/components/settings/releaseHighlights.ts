import { lexer, type Token, type Tokens } from 'marked'
import { stripNoteComments } from '../../lib/releaseNotes'

const REFERENCE = /^(#\d+|[0-9a-f]{7,40})$/i

// Text of a line without pull request and commit references, which only add noise to a highlight.
function plain(tokens: Token[] | undefined): string {
  return (tokens ?? [])
    .map((tok) => {
      if (tok.type === 'html' || tok.type === 'image') return ''
      if (tok.type === 'link' && REFERENCE.test((tok as Tokens.Link).text))
        return ''
      if (tok.type === 'br') return ' '
      const nested = (tok as { tokens?: Token[] }).tokens
      if (nested) return plain(nested)
      return (tok as { text?: string }).text ?? ''
    })
    .join('')
}

function tidy(text: string): string {
  const s = text
    .replace(/\((?:\s|,|closes|fixes)*\)/gi, '')
    .replace(/,?\s*(?:closes|fixes)\s*$/i, '')
    .replace(/\s+/g, ' ')
    .trim()
  return s.charAt(0).toUpperCase() + s.slice(1)
}

/** releaseHighlights returns the first list or table entries of the notes as plain lines. */
export function releaseHighlights(markdown: string, max: number): string[] {
  const out: string[] = []
  const visit = (tokens: Token[]) => {
    for (const tok of tokens) {
      if (tok.type === 'list') {
        for (const item of (tok as Tokens.List).items) {
          out.push(tidy(plain(item.tokens.filter((x) => x.type !== 'list'))))
        }
      } else if (tok.type === 'table') {
        for (const row of (tok as Tokens.Table).rows) {
          out.push(
            tidy(row.map((c) => plain(c.tokens)).find((c) => tidy(c)) ?? ''),
          )
        }
      }
    }
  }
  const tokens = lexer(stripNoteComments(markdown), { gfm: true })
  visit(tokens)
  if (!out.some(Boolean)) {
    for (const tok of tokens) {
      if (tok.type === 'paragraph')
        out.push(tidy(plain((tok as Tokens.Paragraph).tokens)))
    }
  }
  return [...new Set(out.filter(Boolean))].slice(0, max)
}

// ref: f4bdecc7bfad
