// Install prompts a saved custom template leaves in its compose YAML. The
// shapes mirror internal/compose/resolve.go (savedSecretKeyRe) and magicvars.go.

export type PromptKind = 'command' | 'entrypoint'

export interface SecretPrompt {
  /** Key the server reads from the deploy request env. */
  key: string
  service: string
  kind: PromptKind
}

const PROMPT_RE =
  /\$\{SERVICE_SECRET_([A-Z0-9_]+_(COMMAND|ENTRYPOINT)_SECRET_[0-9]+)\}/g
const GENERATED_RE =
  /\$\{SERVICE_(PASSWORD|USER|BASE64|HEX|REALBASE64|BASE64BYTES)_([A-Za-z0-9_]+?)(?::-[^}]*)?\}/g

export function findSecretPrompts(compose: string): SecretPrompt[] {
  const seen = new Set<string>()
  const out: SecretPrompt[] = []
  for (const m of compose.matchAll(PROMPT_RE)) {
    const key = m[1] ?? ''
    const marker = m[2] ?? ''
    if (seen.has(key)) continue
    seen.add(key)
    const kind: PromptKind = marker === 'ENTRYPOINT' ? 'entrypoint' : 'command'
    const service = key
      .slice(0, key.indexOf(`_${marker}_SECRET_`))
      .toLowerCase()
    out.push({ key, service, kind })
  }
  return out
}

/** Names of values the server generates on install, shown but never typed. */
export function findGeneratedNames(compose: string): string[] {
  const seen = new Set<string>()
  for (const m of compose.matchAll(GENERATED_RE)) {
    seen.add(`${m[1]}_${m[2]}`)
  }
  return [...seen]
}

// ref: c15f55b16a4d
