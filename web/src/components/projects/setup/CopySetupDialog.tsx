import { useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  missingEnvironments,
  planSetupCopy,
  type SetupItem,
  type SetupResult,
  type SetupSnapshot,
} from '../../../lib/projectSetup'
import { useCopySetup, useSetupSnapshot } from '../../../queries/projectSetup'
import { SetupRunGuard } from './SetupRunGuard'
import { clean, settingText, valueText } from './setupText'

export function CopySetupDialog({
  fromId,
  toId,
  onClose,
}: {
  fromId: string
  toId: string
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('projectSetup')
  const from = useSetupSnapshot(fromId)
  const to = useSetupSnapshot(toId)
  const copy = useCopySetup()
  // The plan is frozen at confirmation so a refetch cannot swap it mid run.
  const [confirmed, setConfirmed] = useState<{
    items: SetupItem[]
    from: SetupSnapshot
    to: SetupSnapshot
  } | null>(null)
  const [results, setResults] = useState<Record<string, SetupResult>>({})

  const source = confirmed?.from ?? from.data
  const target = confirmed?.to ?? to.data
  const items =
    confirmed?.items ?? (source && target ? planSetupCopy(source, target) : [])
  const changes = items.filter((i) => !i.kept)
  const stale = from.isFetching || to.isFetching
  const error = from.error ?? to.error ?? copy.error

  const run = () => {
    if (!source || !target) return
    setConfirmed({ items, from: source, to: target })
    copy.mutate({
      items,
      onResult: (key, result) => {
        setResults((prev) => ({ ...prev, [key]: result }))
      },
    })
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !copy.isPending) onClose()
      }}
      keepOpenOnOutsidePress
      size="lg"
      title={t('dialog.title')}
      subtitle={
        source && target
          ? t('dialog.subtitle', {
              from: clean(source.name),
              to: clean(target.name),
            })
          : undefined
      }
    >
      <SetupRunGuard running={copy.isPending} />
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {clean(error.message)}
        </p>
      ) : null}
      {!source || !target ? (
        error ? null : (
          <p className="text-sm text-muted-foreground">{t('loading')}</p>
        )
      ) : (
        <div className="space-y-3 text-sm">
          <p className="text-muted-foreground">{t('dialog.never')}</p>
          {items.length === 0 ? <p>{t('dialog.nothing')}</p> : null}
          <ul className="divide-y divide-border">
            {items.map((item) => (
              <li key={item.key} className="space-y-1 py-2">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium">{settingText(t, item)}</span>
                  {item.raises ? (
                    <Badge variant="warning">{t('dialog.raises')}</Badge>
                  ) : null}
                  {item.kept ? (
                    <Badge variant="muted">
                      {item.unsure ? t('dialog.keptUnsure') : t('dialog.kept')}
                    </Badge>
                  ) : null}
                  {results[item.key] ? (
                    <Badge
                      variant={
                        results[item.key]?.status === 'changed'
                          ? 'success'
                          : 'destructive'
                      }
                    >
                      {t(`status.${results[item.key]?.status}`)}
                    </Badge>
                  ) : null}
                </div>
                <p className="text-muted-foreground">
                  {t('dialog.nowAfter', {
                    now: valueText(t, item.now),
                    after: valueText(t, item.after),
                  })}
                </p>
                {item.changes?.map((c) => (
                  <div key={c.field}>
                    {c.raised ? (
                      <p className="text-tone-warning">
                        {t('dialog.raisedField', {
                          setting: t(`setting.${c.field}`),
                          from: valueText(t, {
                            type: 'limit',
                            n: c.raised.from,
                          }),
                          to: valueText(t, { type: 'limit', n: c.raised.to }),
                        })}
                      </p>
                    ) : null}
                    {c.belowUse === undefined ? null : (
                      <p className="text-tone-warning">
                        {t('dialog.belowUse', {
                          setting: t(`setting.${c.field}`),
                          used: c.belowUse,
                        })}
                      </p>
                    )}
                  </div>
                ))}
                {item.dropsArtifacts ? (
                  <p className="text-tone-warning">{t('dialog.drops')}</p>
                ) : null}
                {item.noKeys ? (
                  <p className="text-tone-warning">{t('dialog.noKeys')}</p>
                ) : null}
                {results[item.key]?.detail ? (
                  <p className="text-muted-foreground">
                    {clean(results[item.key]?.detail ?? '')}
                  </p>
                ) : null}
              </li>
            ))}
          </ul>
          {missingEnvironments(source, target).map((env) => (
            <p key={env.id} className="text-muted-foreground">
              {t('dialog.skipped', { environment: clean(env.name) })}
            </p>
          ))}
          {source.partial || target.partial ? (
            <p className="text-muted-foreground">{t('partial')}</p>
          ) : null}
        </div>
      )}
      <ModalFooter>
        <Button variant="outline" disabled={copy.isPending} onClick={onClose}>
          {confirmed ? t('dialog.close') : t('dialog.cancel')}
        </Button>
        {confirmed ? null : (
          <Button disabled={changes.length === 0 || stale} onClick={run}>
            {t('dialog.confirm', { total: changes.length })}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 348ce5ab11b0
