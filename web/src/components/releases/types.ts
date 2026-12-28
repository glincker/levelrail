export interface RunStep {
  app: string
  image: string
  deployed_image?: string
  status: string
  error?: string
  ref?: string
  commit_sha?: string
  previous_commit_sha?: string
  build_id?: string
  attempt_id?: string
  warnings?: string
  needs_approval?: boolean
  approved?: boolean
}

export interface Run {
  id: string
  status: string
  actor: string
  created_at: string
  steps: RunStep[]
}

export const ACTIVE_RUN_STATUSES = ['building', 'waiting_approval', 'running']

export function isActiveRun(run: Run | null | undefined) {
  return run ? ACTIVE_RUN_STATUSES.includes(run.status) : false
}

export interface MemberChoice {
  source: 'image' | 'ref'
  value: string
}

export function memberBody(choices: Record<string, MemberChoice>) {
  const images: Record<string, string> = {}
  const refs: Record<string, string> = {}
  for (const [app, choice] of Object.entries(choices)) {
    const value = choice.value.trim()
    if (value === '') continue
    if (choice.source === 'ref') refs[app] = value
    else images[app] = value
  }
  return { images, refs }
}

// ref: 7b37db9dc1d1
