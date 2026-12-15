// Wire types for GET /api/v1/apps/{name}/builds/{id}/attestation?verify=1 (internal/api/build_attestation.go).

export type AttestationStatus = 'verified' | 'invalid' | 'unsigned'

export interface AttestationVerification {
  status: AttestationStatus
  reason?: string
  key_id?: string
  subject_digest?: string
  image_digest?: string
  digest_match: boolean
  running: boolean
}

export interface BuildAttestationResult {
  build_id: string
  verification: AttestationVerification
}

// Where the effective scan policy of an app came from.
export type PolicySource = 'app' | 'project' | 'instance'

// "" follows the instance default.
export type ProjectScanPolicyWord = '' | 'off' | 'warn' | 'enforce'

export interface ProjectScanPolicy {
  project_id: string
  policy: ProjectScanPolicyWord
  gate: string
  set: boolean
}

// ref: 359d5f16ce05
