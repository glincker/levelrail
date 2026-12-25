/** Splits the one-path-per-line text; the server validates and normalizes each path. */
export function parseExcludes(text: string): string[] {
  return text
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '')
}

// ref: 5128219462ab
