export interface ConnectionProfile {
  id: string
  name: string
  host?: string
  port: number
  user?: string
  hostKeyFingerprint?: string
  labels: Record<string, string>
  provider: string
  accountId?: string
  machineId?: string
  credentialName?: string
  credentialStatus?: 'stored' | 'missing'
  holder?: string
  heldBy?: 'this' | 'remote'
  nodeId?: string
}

export interface ConnectionProfileInput {
  name: string
  host?: string
  port?: number
  user?: string
  hostKeyFingerprint?: string
  provider: string
  accountId?: string
  machineId?: string
  credentialName?: string
}

export interface ProfileSignature {
  status: 'self' | 'trusted' | 'untrusted' | 'invalid'
  keyId: string
  installId?: string
  fingerprint?: string
  label?: string
}

export interface ProfileImportResult {
  imported: boolean
  signature: ProfileSignature
  created: string[]
  updated: string[]
  skipped: string[]
  preview?: string[]
  secretsStored: string[]
}

export interface ProfileImportInput {
  bundle?: unknown
  sealed?: string
  passphrase?: string
  trustKeyId?: string
  label?: string
  overwrite?: boolean
}

export interface TrustedInstance {
  keyId: string
  fingerprint: string
  label: string
  addedBy?: string
}

export interface TrustedInstancesResponse {
  self?: TrustedInstance
  trusted: TrustedInstance[]
}

export interface SealedExportInput {
  passphrase: string
  password: string
}

export interface SealedExportResult {
  sealed: string
  keyId: string
  profiles: number
  secrets: number
}

// ref: 678acf366840
