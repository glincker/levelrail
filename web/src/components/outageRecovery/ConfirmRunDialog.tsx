import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { rowKey, summarize, type RecoveryItem } from '../../lib/outageRecovery'

function PickEffects({ item }: { item: RecoveryItem }) {
  const { t } = useTranslation('outageRecovery')
  const { rerun } = item
  const lines = [
    item.side_effects.includes('deploys') ? t('effect.deploys') : null,
    rerun?.targets?.length
      ? t('confirm.targets', { names: rerun.targets.join(', ') })
      : null,
    rerun?.hidden_targets
      ? t('confirm.hidden', { count: rerun.hidden_targets })
      : null,
    rerun?.starts?.length
      ? t('confirm.starts', { names: rerun.starts.join(', ') })
      : null,
    rerun?.newer_deployment ? t('pickReason.newer_deployment') : null,
    item.pick_reasons?.includes('build_error')
      ? t('pickReason.build_error')
      : null,
    // A deploy has no rerun effects to read, its target is the app itself.
    rerun?.known || item.kind === 'deploy' ? null : t('pickReason.unknown'),
  ].filter(Boolean)
  return (
    <ul className="break-words">
      {lines.map((line) => (
        <li key={line}>{line}</li>
      ))}
    </ul>
  )
}

export function ConfirmRunDialog({
  items,
  onClose,
  onConfirm,
}: {
  items: RecoveryItem[]
  onClose: () => void
  onConfirm: () => void
}) {
  const { t } = useTranslation('outageRecovery')
  const { picks, kinds } = summarize(items)
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('confirm.title', { count: items.length })}
      subtitle={t('confirm.subtitle')}
    >
      <div className="space-y-3 text-sm">
        {picks.length > 0 ? (
          <div className="space-y-1 text-tone-warning">
            <p className="font-medium">
              {t('confirm.picks', { count: picks.length })}
            </p>
            <ul className="list-disc space-y-1 pl-5 text-xs">
              {picks.map((i) => (
                <li key={rowKey(i)}>
                  <span className="font-mono break-all">{i.name}</span>
                  <PickEffects item={i} />
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        <ul className="space-y-1">
          {kinds.map((k) => (
            <li key={k.kind} className="flex flex-wrap gap-x-2">
              <span className="font-medium">
                {t(`confirm.kind.${k.kind}`, { count: k.count })}
              </span>
              <span className="text-muted-foreground">
                {[
                  k.kind === 'backup' ? t('confirm.newBackup') : null,
                  k.kind === 'deploy' ? t('confirm.deploys') : null,
                  k.runsCommand > 0
                    ? t('confirm.runsCommand', { count: k.runsCommand })
                    : null,
                  k.sendsCall > 0
                    ? t('confirm.sendsCall', { count: k.sendsCall })
                    : null,
                ]
                  .filter(Boolean)
                  .join(', ')}
              </span>
            </li>
          ))}
        </ul>
        {kinds.some((k) => k.kind === 'pipeline') ? (
          <p className="text-muted-foreground">{t('confirm.pipelineNote')}</p>
        ) : null}
      </div>
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('confirm.cancel')}
        </Button>
        <Button type="button" onClick={onConfirm}>
          {t('confirm.run', { count: items.length })}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 4310a062717b
