// Untrusted text: show control and bidi characters as escapes so it cannot disguise itself.
export function visibleText(value: string): string {
  return value.replace(/[\p{Cc}\p{Cf}]/gu, (ch) =>
    ch === '\n' || ch === '\t' || ch === '\r'
      ? ch
      : `\\u{${(ch.codePointAt(0) ?? 0).toString(16)}}`,
  )
}

// ref: 82b5162338bd
