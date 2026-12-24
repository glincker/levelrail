import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import {
  useApproveTemplateSourceEntry,
  useTemplateSourceEntry,
  type TemplateSourceEntry,
} from '../../../queries/templateSources'

// The files come from an outside repository: they are only ever rendered as text.
export function ReviewTemplateDialog({
  source,
  entry,
  enabled,
  onClose,
}: {
  source: string
  entry: TemplateSourceEntry
  enabled: boolean
  onClose: () => void
}) {
  const { t } = useTranslation('templateSources')
  const detail = useTemplateSourceEntry(source, entry.id)
  const approve = useApproveTemplateSourceEntry(source)
  const data = detail.data
  const flags = data?.flags ?? []
  const approved = data?.review === 'approved'
  const failure = detail.error ?? approve.error

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="xl"
      title={t('review.title', { name: entry.id })}
      subtitle={t('review.description')}
    >
      <div className="space-y-4">
        {failure ? (
          <Alert variant="destructive">
            <AlertDescription className="flex flex-wrap items-center gap-2">
              {failure.message}
              <Button
                size="xs"
                variant="outline"
                loading={detail.isFetching}
                onClick={() => {
                  approve.reset()
                  void detail.refetch()
                }}
              >
                {t('review.reload')}
              </Button>
            </AlertDescription>
          </Alert>
        ) : null}
        {detail.isPending ? <ListSkeleton /> : null}
        {data ? (
          <>
            {flags.length > 0 ? (
              <Alert variant="warning">
                <AlertDescription>
                  <p>{t('review.flagged')}</p>
                  <ul className="mt-1 list-disc ps-5">
                    {flags.map((f, i) => (
                      <li key={i} className="break-all">
                        {t('review.flagLine', {
                          file: t(
                            f.file === 'manifest'
                              ? 'review.manifestFile'
                              : 'review.composeFile',
                          ),
                          line: f.line,
                        })}{' '}
                        <span className="font-mono">{f.name}</span>
                      </li>
                    ))}
                  </ul>
                </AlertDescription>
              </Alert>
            ) : null}
            <CodeBlock
              title={t('review.manifestFile')}
              language="yaml"
              code={data.manifest}
              maxHeight="lg"
              wrap
            />
            <CodeBlock
              title={t('review.composeFile')}
              language="yaml"
              code={data.compose}
              maxHeight="lg"
              wrap
            />
            <p className="text-xs break-all text-muted-foreground">
              {t('review.hash')}{' '}
              <span className="font-mono">{data.content_hash}</span>
            </p>
          </>
        ) : null}
      </div>
      <ModalFooter status={approved ? t('review.already') : t('review.exact')}>
        <Button variant="outline" onClick={onClose}>
          {t('close')}
        </Button>
        {data && !approved ? (
          <Button
            writeAction
            disabled={!enabled || detail.isFetching}
            loading={approve.isPending}
            onClick={() => {
              approve.mutate(
                { id: entry.id, contentHash: data.content_hash },
                {
                  onSuccess: () => {
                    toast.add({
                      type: 'success',
                      title: t('review.done', { name: entry.id }),
                    })
                    onClose()
                  },
                },
              )
            }}
          >
            {t('review.approve')}
          </Button>
        ) : null}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 0d6ca63c1ae9
