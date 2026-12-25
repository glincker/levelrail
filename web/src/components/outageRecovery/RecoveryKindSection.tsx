import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  canSend,
  needsPick,
  rowKey,
  type RecoveryKind,
} from '../../lib/outageRecovery'
import { RecoveryRow } from './RecoveryRow'
import { isPicked, type RunState } from './runState'

export function RecoveryKindSection({
  section,
  run,
  onPick,
}: {
  section: RecoveryKind
  run: RunState
  onPick: (keys: string[], value: boolean) => void
}) {
  const { t } = useTranslation('outageRecovery')
  const headingId = useId()
  const items = section.state === 'ok' ? section.items : []
  const busy = run.phase === 'running'
  const open = items.filter((i) => canSend(i) && !run.sent[rowKey(i)])
  const plain = open.filter((i) => !needsPick(i))
  const all = plain.length > 0 && plain.every((i) => isPicked(run, i))
  return (
    <section
      aria-labelledby={headingId}
      className="rounded-md border bg-card text-card-foreground"
    >
      <div className="flex flex-wrap items-center gap-2 px-3 py-2">
        <h2 id={headingId} className="text-sm font-semibold">
          {t(`kind.${section.kind}`, { defaultValue: section.kind })}
        </h2>
        {section.state === 'ok' ? (
          <span className="text-xs text-muted-foreground">
            {t('section.listed', { count: items.length })}
          </span>
        ) : (
          <Badge
            variant="muted"
            className={
              section.state === 'off'
                ? 'text-muted-foreground'
                : 'text-tone-warning'
            }
          >
            {t(`state.${section.state}`)}
          </Badge>
        )}
        {section.more ? (
          <span className="text-xs text-tone-warning">{t('section.more')}</span>
        ) : null}
        {plain.length > 0 && open.length > plain.length ? (
          <span className="text-xs text-tone-warning">
            {t('section.leftOut', { count: open.length - plain.length })}
          </span>
        ) : null}
        {plain.length > 0 ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="ml-auto"
            disabled={busy}
            onClick={() => {
              // Ticking all leaves hand picked rows alone; unticking clears them too.
              onPick((all ? open : plain).map(rowKey), !all)
            }}
          >
            {t(all ? 'section.none' : 'section.all')}
          </Button>
        ) : null}
      </div>
      {section.state !== 'ok' && section.note ? (
        <p className="border-t px-3 py-2 text-xs text-muted-foreground">
          {section.note}
        </p>
      ) : null}
      {items.length > 0 ? (
        <ul className="divide-y border-t">
          {items.map((item) => {
            const key = rowKey(item)
            return (
              <RecoveryRow
                key={key}
                item={item}
                picked={isPicked(run, item)}
                sent={run.sent[key]}
                disabled={busy}
                result={run.results[key]}
                onPick={(value) => {
                  onPick([key], value)
                }}
              />
            )
          })}
        </ul>
      ) : null}
    </section>
  )
}

// ref: 88c3d36fd603
