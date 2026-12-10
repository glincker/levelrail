export interface BisectRelease {
  deploy_id: string
  image: string
  commit_sha?: string
  started_at: string
}

export interface DeployBisect {
  last_good: BisectRelease
  first_bad: BisectRelease
  next?: BisectRelease
  culprit?: BisectRelease
  suspects?: BisectRelease[]
  remaining: number
  steps_left: number
}

// ref: 830f5486d388
