import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  useFinishAfterRestore,
  useKeepAfterRestore,
  type AfterRestoreReview,
} from '../../queries/afterRestore'
import { AfterRestoreRow } from './AfterRestoreRow'

export default function AfterRestoreDialog({
  review,
  onClose,
}: {
  review: AfterRestoreReview
  onClose: () => void
}) {
  const { t } = useTranslation('afterRestore')
  const keep = useKeepAfterRestore()
  const finish = useFinishAfterRestore()
  const undecided = review.items.filter((i) => !i.kept)
  const unreachable = review.unreachable?.length ?? 0
  const error = keep.error ?? finish.error

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={t('title')}
      subtitle={t('intro')}
      focusBody
      keepOpenOnOutsidePress
    >
      <div className="space-y-3 text-sm">
        {review.items.length > 0 ? (
          <ul className="divide-y divide-border rounded-md border">
            {review.items.map((i) => (
              <AfterRestoreRow
                key={`${i.server_id}:${i.container_id}`}
                item={i}
              />
            ))}
          </ul>
        ) : (
          <p>{t('empty')}</p>
        )}
        {unreachable > 0 ? (
          <p className="text-tone-warning">
            {t('unreachable', { count: unreachable })}
          </p>
        ) : null}
        {review.ended_moves?.length ? (
          <ul className="space-y-1">
            {review.ended_moves.map((m) => (
              <li key={`${m.kind}:${m.name}`} className="break-words">
                {t(m.stopped ? 'moveEndedStopped' : 'moveEnded', {
                  name: m.name,
                })}
              </li>
            ))}
          </ul>
        ) : null}
        {error ? (
          <p role="alert" className="text-destructive">
            {error.message}
          </p>
        ) : null}
        <p className="text-xs text-muted-foreground">{t('doneNote')}</p>
      </div>
      <ModalFooter>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={undecided.length === 0 || keep.isPending}
          onClick={() => keep.mutate(undecided)}
        >
          {t('keepAll')}
        </Button>
        <Button
          type="button"
          size="sm"
          disabled={undecided.length > 0 || unreachable > 0 || finish.isPending}
          onClick={() =>
            finish.mutate(review.review_id ?? '', { onSuccess: onClose })
          }
        >
          {t('done')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 004985328754
