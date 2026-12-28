import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import type { RepoIssue } from '../../queries/issues'

/** RepoIssueButton links to the issue when one exists, else opens it. */
export function RepoIssueButton({
  issue,
  pending,
  onOpen,
}: {
  issue: RepoIssue | undefined
  pending: boolean
  onOpen: () => Promise<unknown>
}) {
  const { t } = useTranslation('errors')
  if (issue) {
    return (
      <a
        href={issue.url}
        target="_blank"
        rel="noreferrer"
        className="inline-flex items-center gap-1 text-sm underline"
      >
        <ExternalLinkGlassIcon className="size-4.5" aria-hidden="true" />
        {t('repoIssue.view', { number: issue.number })}
      </a>
    )
  }
  return (
    <Button
      type="button"
      size="sm"
      variant="outline"
      disabled={pending}
      onClick={() => {
        onOpen().catch((e: unknown) => {
          toast.add({
            title: t('repoIssue.failed'),
            description: e instanceof Error ? e.message : String(e),
            type: 'error',
          })
        })
      }}
    >
      {t('repoIssue.open')}
    </Button>
  )
}
