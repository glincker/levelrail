// Wire shapes for port choices and the preview verdict
// (internal/compose/choices.go, internal/api/compose_verdict.go).

export type PortChoiceMode = 'domain' | 'keep' | 'skip' | 'file'

export interface PortChoice {
  service: string
  container_port: number
  protocol?: string
  mode: PortChoiceMode
  host_port?: number
  bind?: 'private' | 'public' | 'lan'
  domain?: string
}

export interface ComposePortEntry {
  suggestion: PortChoice
  choice?: PortChoice
}

export type ComposeVerdict = 'ok' | 'choice' | 'blocked'

export interface ComposeVerdictItem {
  id: string
  code: string
  status: 'choice' | 'blocked'
  service?: string
  key?: string
  message: string
  fix?: {
    summary: string
    options?: { label: string; choice: PortChoice }[]
  }
}

export interface ComposeNextStep {
  code: string
  message: string
  command?: string
}

// ref: 0c3b87dc7646
