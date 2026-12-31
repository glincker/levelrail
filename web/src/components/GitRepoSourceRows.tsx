import { useTranslation } from 'react-i18next'
import { useMemo, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { Combobox } from '@/components/ui/combobox'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { GitConnectionBanner } from './GitConnectionHealth'
import { GitRepoListPicker } from './GitRepoListPicker'
import type { NormalizedRepoOption } from '../lib/gitRepoOptions'
import { useGitConnectionBranches } from '../queries/gitConnections'
import { branchNameProblem, repoUrlProblem } from '../lib/formChecks'
import type { GitProviderStatus } from '../types/gitProviders'
import type { GitRepoSourceValue } from './GitRepoSourcePicker'

// Tab content for GitRepoSourcePicker's five tabs, split across this file
// and GitRepoSimpleProviderRows.tsx to stay under the 500-line cap.
// GitLab is the outlier (numeric id key, auto-selects its default branch,
// free-text branch fallback when can_list_branches is false), so it
// keeps its own body here; GitHub/Bitbucket/Gitea share one in the other
// file. Icon/label/connected-dot live in the TabsTrigger, not here.

export function NotConnectedPrompt({
  name,
  settingsPath,
}: Readonly<{
  name: string
  settingsPath: string
}>) {
  const { t: tg } = useTranslation('gitRepos')
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-dashed border-border px-3 py-2.5 text-sm">
      <span className="text-muted-foreground">
        {tg('sourceRows.connectPrompt', { name })}
      </span>
      <Link
        to={settingsPath}
        className="shrink-0 text-xs font-medium text-primary underline underline-offset-2"
      >
        {tg('sourceRows.connect')}
      </Link>
    </div>
  )
}

export interface ProviderRowProps {
  readonly provider: GitProviderStatus
  readonly disabled?: boolean
  readonly onSelect: (value: GitRepoSourceValue) => void
  /** Normalized clone URL -> service name, for the "already running as X"
   *  badge. Computed once in GitRepoSourcePicker.tsx and shared across all
   *  four rows, rather than each row fetching it separately. */
  readonly runningRepoByUrl: Map<string, string>
}

export function GitLabProviderRow({
  provider,
  disabled,
  onSelect,
  runningRepoByUrl,
}: ProviderRowProps) {
  const { t: tg } = useTranslation('gitRepos')
  const enabled = provider.connected
  const [selected, setSelected] = useState<NormalizedRepoOption | null>(null)
  const [branch, setBranch] = useState('')

  const ref = selected?.providerRef
  const branches = useGitConnectionBranches(
    ref && ref.kind !== 'github' ? ref.connectionId : '',
    ref && ref.kind !== 'github' ? ref.repo : '',
    provider.can_list_branches && selected !== null,
  )
  const branchOptions = useMemo(
    () => (branches.data ?? []).map((b) => ({ value: b.name, label: b.name })),
    [branches.data],
  )

  function selectProject(option: NormalizedRepoOption) {
    setSelected(option)
    setBranch(option.defaultBranch)
    onSelect({
      provider: 'gitlab',
      repoUrl: option.cloneUrl,
      branch: option.defaultBranch,
      providerRef: option.providerRef,
    })
  }

  if (!enabled) {
    return (
      <NotConnectedPrompt name="GitLab" settingsPath="/settings/gitlab-app" />
    )
  }

  return (
    <div className="space-y-2">
      <GitConnectionBanner provider={provider} />
      <Field>
        <FieldLabel htmlFor="git-picker-gitlab-project">
          {tg('sourceRows.project')}
        </FieldLabel>
        <GitRepoListPicker
          provider="gitlab"
          enabled={enabled}
          noun="projects"
          searchInputId="git-picker-gitlab-project"
          selectedKey={selected?.key ?? ''}
          disabled={disabled}
          runningRepoByUrl={runningRepoByUrl}
          onSelect={selectProject}
        />
      </Field>

      {selected && provider.can_list_branches ? (
        <Field>
          <FieldLabel htmlFor="git-picker-gitlab-branch">
            {tg('sourceRows.branch')}
          </FieldLabel>
          <Combobox
            id="git-picker-gitlab-branch"
            options={branchOptions}
            value={branch}
            isLoading={branches.isLoading}
            disabled={disabled}
            placeholder={tg('sourceRows.selectBranch')}
            searchPlaceholder={tg('sourceRows.searchBranches')}
            onValueChange={(ref) => {
              setBranch(ref)
              onSelect({
                provider: 'gitlab',
                repoUrl: selected.cloneUrl,
                branch: ref,
                providerRef: selected.providerRef,
              })
            }}
          />
          {branches.isError ? (
            <p className="text-sm text-destructive">{branches.error.message}</p>
          ) : null}
        </Field>
      ) : null}

      {selected && !provider.can_list_branches ? (
        <Field>
          <FieldLabel htmlFor="git-picker-gitlab-branch">
            {tg('sourceRows.branch')}
          </FieldLabel>
          <Input
            id="git-picker-gitlab-branch"
            className="font-mono"
            autoComplete="off"
            spellCheck={false}
            value={branch}
            disabled={disabled}
            onChange={(e) => {
              const next = e.target.value
              setBranch(next)
              if (next.trim()) {
                onSelect({
                  provider: 'gitlab',
                  repoUrl: selected.cloneUrl,
                  branch: next.trim(),
                  providerRef: selected.providerRef,
                })
              }
            }}
          />
          <p className="text-xs text-muted-foreground">
            {tg('sourceRows.noBranchListing')}
          </p>
        </Field>
      ) : null}
    </div>
  )
}

// URL + branch + optional PAT. Field ids are distinct from
// GitBuildSourceFields's own Repository URL / Branch inputs lower in the
// same form, so the two never collide as duplicate accessible names.
export function ManualSourceRow({
  disabled,
  onSelect,
}: {
  disabled?: boolean
  onSelect: (value: GitRepoSourceValue) => void
}) {
  const [repoUrl, setRepoUrl] = useState('')
  const [branch, setBranch] = useState('')
  const [token, setToken] = useState('')
  const { t } = useTranslation('formChecks')
  const { t: tg } = useTranslation('gitRepos')
  const branchProblem = branchNameProblem(branch)
  const urlProblem = repoUrlProblem(repoUrl)

  function emit(nextRepoUrl: string, nextBranch: string, nextToken: string) {
    if (nextRepoUrl.trim() && nextBranch.trim()) {
      onSelect({
        provider: 'manual',
        repoUrl: nextRepoUrl.trim(),
        branch: nextBranch.trim(),
        token: nextToken.trim() || undefined,
      })
    }
  }

  return (
    <div className="space-y-2">
      <Field>
        <FieldLabel htmlFor="git-picker-manual-url">
          {tg('sourceRows.pasteUrl')}
        </FieldLabel>
        <Input
          id="git-picker-manual-url"
          className="font-mono"
          placeholder="https://github.com/you/app.git"
          autoComplete="off"
          spellCheck={false}
          disabled={disabled}
          value={repoUrl}
          aria-invalid={urlProblem ? true : undefined}
          onChange={(e) => {
            setRepoUrl(e.target.value)
            emit(e.target.value, branch, token)
          }}
        />
        {urlProblem ? (
          <p className="text-xs text-destructive">
            {t(`formChecks:${urlProblem}`)}
          </p>
        ) : null}
      </Field>
      <Field>
        <FieldLabel htmlFor="git-picker-manual-branch">
          {tg('sourceRows.branch')}
        </FieldLabel>
        <Input
          id="git-picker-manual-branch"
          className="font-mono"
          placeholder="main"
          autoComplete="off"
          spellCheck={false}
          disabled={disabled}
          value={branch}
          aria-invalid={branchProblem ? true : undefined}
          onChange={(e) => {
            setBranch(e.target.value)
            emit(repoUrl, e.target.value, token)
          }}
        />
        {branchProblem ? (
          <p className="text-xs text-destructive">
            {t(`formChecks:${branchProblem}`)}
          </p>
        ) : null}
      </Field>
      <Field>
        <FieldLabel htmlFor="git-picker-manual-token">
          {tg('sourceRows.deployToken')}
        </FieldLabel>
        <Input
          id="git-picker-manual-token"
          type="password"
          autoComplete="off"
          spellCheck={false}
          placeholder={tg('sourceRows.pat')}
          disabled={disabled}
          value={token}
          onChange={(e) => {
            setToken(e.target.value)
            emit(repoUrl, branch, e.target.value)
          }}
        />
      </Field>
    </div>
  )
}
