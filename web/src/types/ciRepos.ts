// Wire type for build only repositories, matching ciRepoResource in
// internal/api/ci_repos.go.
export interface CIRepo {
  name: string
  kind: string
  repo_url?: string
  branch?: string
}

// ref: 25e3622ec8e9
