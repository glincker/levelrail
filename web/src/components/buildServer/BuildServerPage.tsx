import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { HammerGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { PageHeader } from '@/components/shell/PageHeader'
import { useCIRepos } from '../../queries/ciRepos'
import { AddRepoDialog } from './AddRepoDialog'
import { RepoRow } from './RepoRow'
import { Summary } from '@/components/ui/summary'

const IMPORT_COMMAND =
  'lrail pipelines import github .github/workflows --out pipelines'

export function BuildServerPage() {
  const { t } = useTranslation('pipelines')
  const query = useCIRepos()
  const [adding, setAdding] = useState(false)
  const repos = query.data ?? []
  const addButton = (
    <Button onClick={() => setAdding(true)}>
      <PlusGlassIcon size="1.4em" aria-hidden="true" />
      {t('buildServer.add')}
    </Button>
  )

  return (
    <div className="space-y-4">
      <PageHeader
        title={t('buildServer.title')}
        description={t('buildServer.description')}
        actions={repos.length > 0 ? addButton : undefined}
      />
      {query.isLoading ? (
        <TableSkeleton columnCount={3} rowCount={3} />
      ) : query.error ? (
        <Alert variant="destructive">
          <AlertDescription>{query.error.message}</AlertDescription>
        </Alert>
      ) : repos.length === 0 ? (
        <EmptyState
          icon={<HammerGlassIcon className="size-6" />}
          title={t('buildServer.emptyTitle')}
          description={t('buildServer.emptyBody')}
          action={addButton}
        />
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border bg-card">
          {repos.map((repo) => (
            <RepoRow key={repo.name} repo={repo} />
          ))}
        </ul>
      )}
      <details className="text-sm">
        <Summary className="text-muted-foreground">
          {t('buildServer.importHint')}
        </Summary>
        <CodeBlock
          className="mt-2 max-w-2xl"
          code={IMPORT_COMMAND}
          language="bash"
          label={t('buildServer.importLabel')}
        />
      </details>
      {adding ? <AddRepoDialog onClose={() => setAdding(false)} /> : null}
    </div>
  )
}

// ref: 992617855a08
