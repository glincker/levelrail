import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { GitBranchGlassIcon } from '@thesvg/ui-react'
import { EmptyState } from '@/components/ui/empty-state'
import { Button } from '@/components/ui/button'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { GitRepoListPicker } from '@/components/GitRepoListPicker'
import { splitRepo } from '@/lib/gitWriteback'
import { writebackAuthorQueryOptions } from '@/queries/gitWriteback'
import { WritebackEditor } from './WritebackEditor'
import { WritebackTree } from './WritebackTree'

const NO_RUNNING_REPOS = new Map<string, string>()

export function GitWritebackPage() {
  const { t } = useTranslation('gitWriteback')
  const [repoName, setRepoName] = useState('')
  const [dir, setDir] = useState('')
  const [filePath, setFilePath] = useState('')
  const [round, setRound] = useState(0)
  const parts = splitRepo(repoName)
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
          <div className="grid gap-4 lg:grid-cols-[16rem_1fr]">
            <WritebackTree
              owner={owner}
              repo={repo}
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
        <GitRepoListPicker
          provider="github"
          enabled
          selectedKey=""
          runningRepoByUrl={NO_RUNNING_REPOS}
          onSelect={(option) => pick(option.displayPath)}
        />
      )}
    </PageTemplate>
  )
}
