import type { TemplateEnvPrompt, TemplateInstallInput } from '../types/compose'
import { normalizeDomainInput } from './domainWizard'

export type EnvFieldKind = 'required' | 'generated' | 'optional'

export interface EnvFormGroups {
  required: TemplateEnvPrompt[]
  generated: TemplateEnvPrompt[]
  optional: TemplateEnvPrompt[]
}

export const APP_NAME_PATTERN = /^[a-z][a-z0-9-]{0,39}$/
const DOMAIN_PATTERN =
  /^(?=.{1,253}$)([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+([a-z]{2,}|xn--[a-z0-9-]{2,59})$/

/** envFieldKind: generated wins, then a required prompt with no default, else optional. */
export function envFieldKind(p: TemplateEnvPrompt): EnvFieldKind {
  if (p.generate) return 'generated'
  return p.required && !p.default ? 'required' : 'optional'
}

export function groupEnvPrompts(prompts: TemplateEnvPrompt[]): EnvFormGroups {
  const groups: EnvFormGroups = { required: [], generated: [], optional: [] }
  for (const p of prompts) groups[envFieldKind(p)].push(p)
  return groups
}

export interface FormValues {
  managedDatabase?: boolean
  /** Connected provider that sends the app's mail; empty for none. */
  mailProvider?: string
  mailFrom?: string
  /** Opens the app to visitors before its first administrator exists. */
  openBeforeSetup?: boolean
  databaseName?: string
  name: string
  env: Record<string, string>
  customDomain: boolean
  domains: Record<string, string>
  /** Project id, or empty for no project. */
  project?: string
  /** Target node id, or empty for automatic placement. */
  node?: string
}

export type FormErrors = Record<string, string>

/** validateTemplateForm returns an error code per field key ("name", "env:KEY", "domain:svc"). */
export function validateTemplateForm(
  prompts: TemplateEnvPrompt[],
  values: FormValues,
): FormErrors {
  const errors: FormErrors = {}
  if (values.name && !APP_NAME_PATTERN.test(values.name)) errors.name = 'name'
  for (const p of prompts) {
    if (envFieldKind(p) === 'required' && !values.env[p.key]?.trim()) {
      errors[`env:${p.key}`] = 'required'
    }
  }
  if (values.customDomain) {
    for (const [service, raw] of Object.entries(values.domains)) {
      if (raw && !DOMAIN_PATTERN.test(normalizeDomainInput(raw))) {
        errors[`domain:${service}`] = 'domain'
      }
    }
  }
  return errors
}

/** buildInstallPayload drops empty fields so the server applies its defaults and generators. */
export function buildInstallPayload(values: FormValues): TemplateInstallInput {
  const pick = (m: Record<string, string>) =>
    Object.fromEntries(Object.entries(m).filter(([, v]) => v.trim() !== ''))
  return {
    name: values.name || undefined,
    env: pick(values.env),
    domains: values.customDomain
      ? pick(
          Object.fromEntries(
            Object.entries(values.domains).map(([service, host]) => [
              service,
              normalizeDomainInput(host),
            ]),
          ),
        )
      : {},
    project_id: values.project || undefined,
    node_id: values.node || undefined,
    managed_database: values.managedDatabase || undefined,
    database_name: values.managedDatabase
      ? values.databaseName || undefined
      : undefined,
    mail: values.mailProvider
      ? {
          provider_id: values.mailProvider,
          from: values.mailFrom?.trim() || undefined,
        }
      : undefined,
    hold_setup: values.openBeforeSetup ? false : undefined,
  }
}

/** randomSecret makes a client-side value the user can see; the server fills any field left empty. */
export function randomSecret(length = 24): string {
  const bytes = new Uint8Array(length)
  crypto.getRandomValues(bytes)
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0'))
    .join('')
    .slice(0, length)
}
