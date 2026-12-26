import { parseEnvReport, type EnvEntry } from './envParse'

// An input strips newlines, so a pasted block is read before it lands.
// Null means the text is an ordinary name and pastes as usual.
export function pastedEnv(text: string): EnvEntry[] | null {
  const { entries, skipped } = parseEnvReport(text)
  return entries.length > 0 && skipped.length === 0 ? entries : null
}

// ref: adbd85cfa2eb
