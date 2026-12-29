import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { GitBranchGlassIcon } from '@thesvg/ui-react'
import { EmptyState } from '@/components/ui/empty-state'
import { Button } from '@/components/ui/button'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { BrandIcon } from '@/components/BrandIcon'
import { LoadError } from '@/components/LoadError'
import { GitRepoListPicker } from '@/components/GitRepoListPicker'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { splitRepo, WRITEBACK_BRAND } from '@/lib/gitWriteback'
import {
  writebackAuthorQueryOptions,
  type WritebackSource,
} from '@/queries/gitWriteback'
import { WritebackEditor } from './WritebackEditor'
import { WritebackTree } from './WritebackTree'

const NO_RUNNING_REPOS = new Map<string, string>()

const PROVIDERS = [
  { value: 'github', label: 'GitHub' },
  { value: 'gitlab', label: 'GitLab' },
  { value: 'gitea', label: 'Gitea' },
  { value: 'forgejo', label: 'Forgejo' },
  { value: 'bitbucket', label: 'Bitbucket' },
  { value: 'azure_devops', label: 'Azure DevOps' },
] as const

export function GitWritebackPage() {
  const { t } = useTranslation('gitWriteback')
  const [repoName, setRepoName] = useState('')
  const [dir, setDir] = useState('')
  const [filePath, setFilePath] = useState('')
  const [round, setRound] = useState(0)
  const [source, setSource] = useState<WritebackSource>({ provider: 'github' })
  const parts = splitRepo(repoName, source.provider === 'gitlab')
  const owner = parts?.owner ?? ''
  const repo = parts?.repo ?? ''
  const author = useQuery(writebackAuthorQueryOptions(owner, repo))

  const pick = (name: string) => {
    setRepoName(name)
    setDir('')
    setFilePath('')
  }

  return (
    <PageTemplate
      title={t('title')}
      description={t('description')}
      icon={<GitBranchGlassIcon aria-hidden="true" />}
      helpPath="/git-writeback"
    >
      {parts ? (
        <div className="space-y-3">
          <div className="flex items-center gap-2 text-sm">
            <span className="text-muted-foreground">{t('repo.label')}</span>
            <code>{repoName}</code>
            <Button
              type="button"
              size="xs"
              variant="outline"
              onClick={() => pick('')}
            >
              {t('repo.change')}
            </Button>
          </div>
          {author.isError ? (
            <LoadError
              error={author.error}
              onRetry={() => void author.refetch()}
            />
          ) : null}
          <div className="grid gap-4 lg:grid-cols-[16rem_1fr]">
            <WritebackTree
              owner={owner}
              repo={repo}
              source={source}
              dir={dir}
              selected={filePath}
              onDir={setDir}
              onFile={setFilePath}
            />
            {filePath ? (
              <WritebackEditor
                key={`${repoName}:${filePath}:${round}`}
                owner={owner}
                repo={repo}
                source={source}
                path={filePath}
                author={author.data}
                onDone={() => {
                  setFilePath('')
                  setRound((n) => n + 1)
                }}
              />
            ) : (
              <EmptyState
                compact
                icon={<GitBranchGlassIcon size="1.4em" />}
                title={t('file.none')}
              />
            )}
          </div>
        </div>
      ) : (
        <div className="space-y-3">
          <div className="overflow-x-auto">
            <SegmentedControl
              aria-label={t('repo.host')}
              value={source.provider}
              onValueChange={(provider) => setSource({ provider })}
              options={PROVIDERS.map((p) => ({
                ...p,
                icon: (
                  <BrandIcon
                    name={WRITEBACK_BRAND[p.value]}
                    className="size-4"
                  />
                ),
              }))}
            />
          </div>
          <GitRepoListPicker
            key={source.provider}
            provider={source.provider}
            enabled
            selectedKey=""
            runningRepoByUrl={NO_RUNNING_REPOS}
            onSelect={(option) => {
              setSource({
                provider: source.provider,
                connectionId: option.connectionId,
              })
              pick(option.displayPath)
            }}
          />
        </div>
      )}
    </PageTemplate>
  )
}
