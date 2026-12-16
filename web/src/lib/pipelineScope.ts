// Scopes a pipeline can have and the starters that fit instance and project
// ones, which may only use run, test, approval and artifact steps.

export type PipelineScopeFilter = 'all' | 'instance' | 'project' | 'app'

export type PipelineOwner =
  { kind: 'instance' } | { kind: 'project'; id: string }

export function ownerKey(owner: PipelineOwner): string {
  return owner.kind === 'instance' ? 'instance' : `project:${owner.id}`
}

export function parseOwnerKey(key: string): PipelineOwner {
  return key.startsWith('project:')
    ? { kind: 'project', id: key.slice('project:'.length) }
    : { kind: 'instance' }
}

function ownerBase(owner: PipelineOwner): string {
  return owner.kind === 'instance'
    ? '/api/v1/instance'
    : `/api/v1/projects/${encodeURIComponent(owner.id)}`
}

export function ownerPipelinesUrl(owner: PipelineOwner): string {
  const leaf = owner.kind === 'instance' ? 'pipelines' : 'scoped-pipelines'
  return `${ownerBase(owner)}/${leaf}`
}

export function ownerRunsUrl(owner: PipelineOwner): string {
  const leaf =
    owner.kind === 'instance' ? 'pipeline-runs' : 'scoped-pipeline-runs'
  return `${ownerBase(owner)}/${leaf}`
}

// An app name, or the owner of an instance or project pipeline.
export type RunTarget = string | PipelineOwner

export function runUrl(target: RunTarget, runId: string): string {
  const runs =
    typeof target === 'string'
      ? `/api/v1/apps/${encodeURIComponent(target)}/pipeline-runs`
      : ownerRunsUrl(target)
  return `${runs}/${encodeURIComponent(runId)}`
}

export type ScopedTemplateId =
  'health-check' | 'approved-task' | 'repo-tests' | 'build-artifact'

export const SCOPED_TEMPLATES: { id: ScopedTemplateId; yaml: string }[] = [
  {
    id: 'health-check',
    yaml: `version: 1
name: health-check
on:
  schedule: ["*/15 * * * *"]
  manual: {}
jobs:
  check:
    image: alpine:3.20
    env:
      TARGET_URL: https://example.com
    steps:
      - run: wget -q --spider "$TARGET_URL"
`,
  },
  {
    id: 'approved-task',
    yaml: `version: 1
name: approved-task
on:
  manual: {}
jobs:
  task:
    image: alpine:3.20
    steps:
      - uses: approval
        with:
          message: Run this task now?
          approvers: deploy
      - run: echo "replace with your maintenance command"
`,
  },
  {
    id: 'repo-tests',
    yaml: `version: 1
name: repo-tests
on:
  schedule: ["0 3 * * *"]
  manual: {}
jobs:
  test:
    image: golang:1.23
    env:
      REPO_URL: https://github.com/golang/example
    steps:
      - run: git clone --depth 1 "$REPO_URL" .
      - uses: test
        with:
          command: cd hello && go test ./...
`,
  },
  {
    id: 'build-artifact',
    yaml: `version: 1
name: build-artifact
on:
  manual: {}
jobs:
  build:
    image: alpine:3.20
    steps:
      - run: mkdir -p out && date > out/report.txt
      - uses: artifact-upload
        with:
          name: report
          path: out
  verify:
    needs: [build]
    image: alpine:3.20
    steps:
      - uses: artifact-download
        with:
          name: report
          path: in
      - run: cat in/report.txt
`,
  },
]

// ref: 439529e69cf1
