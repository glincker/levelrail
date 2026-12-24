/** Joins argv into one line that can be pasted into a POSIX shell. */
export function shellQuote(argv: string[]): string {
  return argv
    .map((arg) =>
      /^[\w@%+=:,./-]+$/.test(arg) ? arg : `'${arg.replaceAll("'", `'\\''`)}'`,
    )
    .join(' ')
}
