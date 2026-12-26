// CSI, OSC and single-character escape sequences. Same set the server strips from downloads.
const ESCAPES =
  // eslint-disable-next-line no-control-regex
  /\x1b\[[0-9;:?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b.?/g

export function stripAnsi(text: string): string {
  return text.replace(ESCAPES, '')
}

// ref: 76372b1cf918
