import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { TruncatedText } from '@/components/ui/TruncatedText'
import {
  useApplySpread,
  useSpreadPlan,
  type SpreadApplyRequest,
  type SpreadApplyResult,
  type SpreadRow,
} from '@/queries/scheduleSpread'

// A server sentence may hold a colon, which would read as a namespace.
const REASON_CODE = /^[a-z_]+$/

export default function SpreadDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation('scheduleSpread')
  const plan = useSpreadPlan()
  const apply = useApplySpread()
  const [picked, setPicked] = useState<Record<string, boolean>>({})
  const [items, setItems] = useState<NonNullable<
    SpreadApplyResult['items']
  > | null>(null)
  const [undos, setUndos] = useState<SpreadApplyRequest[]>([])
  const rows = plan.data?.rows ?? []
  const isOn = (r: SpreadRow) => picked[r.id] ?? r.selected
  const chosen = rows.filter((r) => r.new_cron && isOn(r)).map((r) => r.id)

  function send(requests: SpreadApplyRequest[]) {
    setItems([])
    setUndos([])
    apply.mutate({
      requests,
      onStep: (res) => {
        setItems((all) => [...(all ?? []), ...(res.items ?? [])])
        const { undo } = res
        if (undo) setUndos((all) => [...all, undo])
      },
    })
  }

  function run() {
    if (!plan.data) return
    const { plan_hash } = plan.data
    send(chosen.map((id) => ({ rows, plan_hash, only: [id] })))
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={t('dialogTitle')}
      subtitle={t('dialogSubtitle', { window: plan.data?.pressure.window })}
    >
      {plan.isPending ? (
        <p className="text-sm text-muted-foreground">{t('planning')}</p>
      ) : plan.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {plan.error.message}
        </p>
      ) : items ? (
        <ul className="space-y-1 text-sm" aria-live="polite">
          {items.map((it) => (
            <li key={it.id} className="flex flex-wrap gap-2">
              <span className="font-medium">{t(`status.${it.status}`)}</span>
              <TruncatedText text={it.id} className="min-w-0 flex-1" />
              {it.message ? (
                <span className="w-full text-muted-foreground">
                  {REASON_CODE.test(it.message)
                    ? t(`reason.${it.message}`)
                    : it.message}
                </span>
              ) : null}
            </li>
          ))}
        </ul>
      ) : rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('nothing')}</p>
      ) : (
        <ul className="divide-y text-sm">
          {rows.map((r) => (
            <li key={r.id} className="flex items-start gap-3 py-2">
              <Checkbox
                aria-label={t('pick', { name: r.id })}
                disabled={!r.new_cron}
                checked={Boolean(r.new_cron) && isOn(r)}
                onCheckedChange={(on) =>
                  setPicked((p) => ({ ...p, [r.id]: on }))
                }
              />
              <div className="min-w-0 flex-1">
                <TruncatedText
                  text={[t(`kind.${r.kind}`), r.target, r.label]
                    .filter(Boolean)
                    .join(' ')}
                />
                <p className="text-muted-foreground tabular-nums">
                  {r.new_cron
                    ? t('change', {
                        from: r.old_cron,
                        to: r.new_cron,
                        zone: r.timezone,
                      })
                    : t(`reason.${r.reason ?? ''}`, {
                        defaultValue: r.reason,
                      })}
                </p>
                {(r.warnings ?? []).map((w) => (
                  <p key={w} className="text-tone-warning">
                    {t(`warning.${w}`)}
                  </p>
                ))}
              </div>
            </li>
          ))}
        </ul>
      )}
      {apply.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {apply.error.message}
        </p>
      ) : null}
      <ModalFooter status={items ? null : t('queueNote')}>
        {undos.length > 0 ? (
          <Button
            variant="outline"
            disabled={apply.isPending}
            onClick={() => send(undos)}
          >
            {t('undo')}
          </Button>
        ) : null}
        <Button variant="outline" onClick={onClose}>
          {t('close')}
        </Button>
        {items ? null : (
          <Button
            disabled={chosen.length === 0 || apply.isPending}
            onClick={run}
          >
            {t('apply', { count: chosen.length })}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 780496a47a34
