// Wire types for repository fixes of a failed build (internal/api/repair_repo_fix.go).
export interface RepoFixLine {
  op: string
  text: string
  line: number
}

export interface RepoFix {
  code: string
  path: string
  new_file: boolean
  diff: RepoFixLine[]
  digest: string
  switch_build_type?: string
  changed_since_deploy: boolean
  title: string
}

export interface RepoFixPreview {
  deploy_id: string
  repo?: string
  provider?: string
  base?: string
  fixes: RepoFix[]
  reason?: string
}

export interface RepoFixPullRequest {
  pull_request: { number: number; url: string; head: string; base: string }
  provider?: string
  commit_sha: string
  switch_build_type?: string
}
