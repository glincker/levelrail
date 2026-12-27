import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ShieldAlertGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { toast } from '@/components/ui/toast'
import { useApprovePreviewEnvironment } from '../queries/previewPolicy'
import type { PreviewEnvironment } from '../types/previewEnvironment'

// ApprovePreviewDialog deploys a held fork pull request once. A fork gets no
// environment variables or secrets unless the reviewer opts in here.
export function ApprovePreviewDialog({
  appName,
  preview,
}: {
  appName: string
  preview: PreviewEnvironment
}) {
  const { t } = useTranslation('previews')
  const [open, setOpen] = useState(false)
  // Kept from when the dialog opened: a refetch must not swap in a commit nobody reviewed.
  const [headSha, setHeadSha] = useState(preview.head_sha)
  const [shareSecrets, setShareSecrets] = useState(false)
  const approve = useApprovePreviewEnvironment(appName)

  function confirm() {
    approve.mutate(
      { prNumber: preview.pr_number, headSha, shareSecrets },
      {
        onSuccess: () => {
          setOpen(false)
          toast.add({
            title: t('approve.deploying', { number: preview.pr_number }),
            type: 'success',
          })
        },
        onError: (error) => {
          toast.add({
            title: t('approve.error'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  return (
    <>
      <Button
        type="button"
        size="sm"
        onClick={() => {
          setHeadSha(preview.head_sha)
          setShareSecrets(false)
          setOpen(true)
        }}
      >
        {t('approve.button')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="sm"
        title={t('approve.title', { number: preview.pr_number })}
        subtitle={t('approve.fromRepo', {
          repo: preview.head_repo ?? t('approve.anotherRepo'),
        })}
        focusBody
      >
        <div className="grid gap-4">
          <Alert variant="destructive">
            <ShieldAlertGlassIcon
              className="text-tone-warning"
              size="1.4em"
              aria-hidden="true"
            />
            <AlertDescription>{t('approve.warning')}</AlertDescription>
          </Alert>
          <p className="font-mono text-xs break-all text-muted-foreground">
            {headSha}
          </p>
          <div className="flex items-start gap-2">
            <Checkbox
              id="approve-share-secrets"
              checked={shareSecrets}
              onCheckedChange={(next) => {
                setShareSecrets(next === true)
              }}
            />
            <div className="space-y-0.5">
              <Label htmlFor="approve-share-secrets">
                {t('approve.shareSecrets')}
              </Label>
              <p className="text-xs text-muted-foreground">
                {t('approve.shareSecretsHint')}
              </p>
            </div>
          </div>
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setOpen(false)
              }}
            >
              {t('approve.cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={approve.isPending}
              onClick={confirm}
            >
              {t('approve.confirm')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
