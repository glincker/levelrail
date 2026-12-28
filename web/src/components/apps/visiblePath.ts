// File names come from inside the container: show control and bidi characters
// as escapes so a crafted name cannot disguise itself.
export function visiblePath(path: string): string {
  return path.replace(
    /[\p{Cc}\p{Cf}]/gu,
    (ch) => `\\u{${(ch.codePointAt(0) ?? 0).toString(16)}}`,
  )
}

// ref: 747cbbd3d326
