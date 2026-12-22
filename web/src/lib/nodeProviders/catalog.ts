import { providerDisplayName } from './displayName'

// Wire shapes for the provider catalog and install jobs. Every parser tolerates
// missing optional fields, null lists and unknown extra fields so an older or newer server never crashes the wizard.
export type CatalogSource = 'builtin' | 'plugin' | 'installable'

export const INSTALL_STEPS = [
  'downloading',
  'verifying',
  'starting',
  'health',
  'ready',
] as const
export type InstallStep = (typeof INSTALL_STEPS)[number]
export type InstallJobStatus = InstallStep | 'failed'

export interface CredentialField {
  name: string
  label: string
  secret: boolean
  required: boolean
  placeholder: string
  hint?: string
}

export interface CredentialMode {
  id: string
  label: string
  summary: string
  recommended: boolean
  docsUrl: string
  fields: CredentialField[]
}

export interface ProviderCatalogEntry {
  id: string
  name: string
  source: CatalogSource
  installed: boolean
  /** thesvg slug, empty when the server sent none. */
  logo: string
  credentialFields: CredentialField[]
  /** Empty for built ins and single mode plugins that only declare fields. */
  credentialModes: CredentialMode[]
  sizeBytes: number
  /** True unless the server says the plugin needs a newer Levelrail. */
  contractOk: boolean
  trustTier: string
  publisher: string
  license: string
  egressHosts: string[]
  abilities: string[]
  /** One line intro from the server, empty when none was sent. */
  summary: string
  links: ProviderLinks
  /** Permissions the token needs, empty for built ins. */
  scopes: string[]
}

export interface ProviderLinks {
  docsHome: string
  consoleHome: string
}

export interface InstallJob {
  status: InstallJobStatus
  error: string
}

type Rec = Record<string, unknown>

function isRec(v: unknown): v is Rec {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

function str(v: unknown): string {
  return typeof v === 'string' ? v : ''
}

function bool(v: unknown, fallback: boolean): boolean {
  return typeof v === 'boolean' ? v : fallback
}

function strList(v: unknown): string[] {
  return Array.isArray(v)
    ? v.filter((x): x is string => typeof x === 'string')
    : []
}

// Only https links are kept so a bad value never becomes a clickable href.
function httpsUrl(v: unknown): string {
  const s = str(v)
  return s.startsWith('https://') ? s : ''
}

export function parseLinks(v: unknown): ProviderLinks {
  const r = isRec(v) ? v : {}
  return {
    docsHome: httpsUrl(r.docs_home),
    consoleHome: httpsUrl(r.console_home),
  }
}

function parseField(v: unknown): CredentialField | null {
  if (!isRec(v)) return null
  const name = str(v.name)
  if (!name) return null
  return {
    name,
    label: str(v.label) || name,
    secret: bool(v.secret, false),
    required: bool(v.required, false),
    placeholder: str(v.placeholder),
    hint: str(v.hint),
  }
}

function parseMode(v: unknown): CredentialMode | null {
  if (!isRec(v)) return null
  const id = str(v.id)
  if (!id) return null
  const fields = Array.isArray(v.fields) ? v.fields : []
  return {
    id,
    label: str(v.label) || id,
    summary: str(v.summary),
    recommended: bool(v.recommended, false),
    docsUrl: httpsUrl(v.docs_url),
    fields: fields
      .map(parseField)
      .filter((f): f is CredentialField => f !== null),
  }
}

function parseSource(v: unknown): CatalogSource | null {
  return v === 'builtin' || v === 'plugin' || v === 'installable' ? v : null
}

export function parseCatalogEntry(v: unknown): ProviderCatalogEntry | null {
  if (!isRec(v)) return null
  const source = parseSource(v.source)
  const id = str(v.id) || str(v.provider)
  if (!source || !id) return null
  const fields = Array.isArray(v.credential_fields) ? v.credential_fields : []
  return {
    id,
    name: providerDisplayName({ id, name: str(v.name) }),
    source,
    installed: bool(v.installed, source !== 'installable'),
    logo: str(v.logo),
    credentialFields: fields
      .map(parseField)
      .filter((f): f is CredentialField => f !== null),
    credentialModes: (Array.isArray(v.credential_modes)
      ? v.credential_modes
      : []
    )
      .map(parseMode)
      .filter((m): m is CredentialMode => m !== null),
    sizeBytes:
      typeof v.size_bytes === 'number' && v.size_bytes > 0 ? v.size_bytes : 0,
    contractOk: bool(v.contract_ok, true),
    trustTier: str(v.trust_tier),
    publisher: str(v.publisher),
    license: str(v.license),
    egressHosts: strList(v.egress_hosts),
    abilities: strList(v.abilities),
    summary: str(v.summary),
    links: parseLinks(v.links),
    scopes: strList(v.scopes),
  }
}

// Legacy resource rows in the same list carry no source and are skipped here.
export function parseProviderCatalog(body: unknown): ProviderCatalogEntry[] {
  if (!Array.isArray(body)) return []
  return body
    .map(parseCatalogEntry)
    .filter((e): e is ProviderCatalogEntry => e !== null)
}

export function parseInstallStart(body: unknown): string {
  return isRec(body) ? str(body.job_id) : ''
}

function parseStatus(v: unknown): InstallJobStatus | null {
  return v === 'failed' || INSTALL_STEPS.some((s) => s === v)
    ? (v as InstallJobStatus)
    : null
}

export function parseInstallJob(body: unknown): InstallJob | null {
  if (!isRec(body)) return null
  const status = parseStatus(body.status)
  return status ? { status, error: str(body.error) } : null
}

export function isTerminal(status: InstallJobStatus): boolean {
  return status === 'ready' || status === 'failed'
}

// ref: 531e530bacd8
