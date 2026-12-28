import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../../lib/apiError'
import type { RepoIssue } from '../../queries/issues'

const CONFIRM_KEYS: Record<string, string> = {
  confirm_public_repo: 'repoIssue.confirmPublic',
  confirm_unknown_repo: 'repoIssue.confirmUnknown',
}

/** RepoIssueButton links to the issue when one exists, else opens it. */
export function RepoIssueButton({
  issue,
  pending,
  onOpen,
}: {
  issue: RepoIssue | undefined
  pending: boolean
  onOpen: (confirmPublic?: boolean) => Promise<unknown>
}) {
  const { t } = useTranslation('errors')
  const [confirmKey, setConfirmKey] = useState<string | null>(null)

  function open(confirmPublic?: boolean) {
    onOpen(confirmPublic).then(
      () => {
        setConfirmKey(null)
      },
      (e: unknown) => {
        const key = e instanceof ApiError ? CONFIRM_KEYS[e.code ?? ''] : ''
        if (key) {
          setConfirmKey(key)
          return
        }
        setConfirmKey(null)
        toast.add({
          title: t('repoIssue.failed'),
          description: e instanceof Error ? e.message : String(e),
          type: 'error',
        })
      },
    )
  }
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
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={pending}
        onClick={() => {
          open()
        }}
      >
        {t('repoIssue.open')}
      </Button>
      <ConfirmDialog
        open={confirmKey !== null}
        onOpenChange={(next) => {
          if (!next) setConfirmKey(null)
        }}
        title={t('repoIssue.confirmTitle')}
        description={confirmKey ? t(confirmKey) : undefined}
        confirmLabel={t('repoIssue.confirmAction')}
        focusCancel
        pending={pending}
        onConfirm={() => {
          open(true)
        }}
      />
    </>
  )
}

// ref: 694fc83de359
