// Whitespace split with simple quote grouping, no shell semantics: the
// server runs the argv directly, as the CLI's apps run does.
export function splitArgv(line: string): string[] {
  const parts = line.match(/"[^"]*"|'[^']*'|\S+/g) ?? []
  return parts.map((p) =>
    (p.startsWith('"') && p.endsWith('"') && p.length >= 2) ||
    (p.startsWith("'") && p.endsWith("'") && p.length >= 2)
      ? p.slice(1, -1)
      : p,
  )
}

// ref: f0d095338ddf
