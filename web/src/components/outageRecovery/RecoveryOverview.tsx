import { useTranslation } from 'react-i18next'
import { formatAbsolute } from '../../lib/dateFormat'
import {
  canSend,
  needsPick,
  unread,
  type Recovery,
} from '../../lib/outageRecovery'

/** What the read covered, and by name what it did not. */
export function RecoveryOverview({
  data,
  app,
}: {
  data: Recovery
  app?: string
}) {
  const { t, i18n } = useTranslation('outageRecovery')
  const gaps = unread(data)
  const sendable = data.kinds.flatMap((k) => k.items).filter(canSend)
  const picks = sendable.filter(needsPick).length
  const names = (kinds: string[]) =>
    new Intl.ListFormat(i18n.language).format(
      kinds.map((k) => t(`kind.${k}`, { defaultValue: k })),
    )
  const incomplete =
    gaps.notChecked.length + gaps.noAccess.length + gaps.more.length > 0
  return (
    <div className="space-y-1 text-sm">
      <p>
        {t('summary.window', {
          since: formatAbsolute(new Date(data.since)),
          until: formatAbsolute(new Date(data.until)),
        })}
      </p>
      <p className="font-medium">
        {data.failed === 0
          ? t(incomplete ? 'summary.noneIncomplete' : 'summary.none')
          : `${t('summary.failed', { count: data.failed })} ${t('summary.canRerun', { count: sendable.length - picks })}`}
      </p>
      {picks > 0 ? <p>{t('summary.needsPick', { count: picks })}</p> : null}
      {gaps.notChecked.length > 0 ? (
        <p className="text-tone-warning">
          {t('summary.notChecked', { kinds: names(gaps.notChecked) })}
        </p>
      ) : null}
      {gaps.noAccess.length > 0 ? (
        <p className="text-tone-warning">
          {t('summary.noAccess', { kinds: names(gaps.noAccess) })}
        </p>
      ) : null}
      {gaps.more.length > 0 ? (
        <p className="text-tone-warning">
          {t('summary.more', { kinds: names(gaps.more) })}
        </p>
      ) : null}
      {app ? (
        <p className="text-muted-foreground">{t('summary.appFilter')}</p>
      ) : null}
      <p className="text-xs text-muted-foreground">{t('summary.notCovered')}</p>
    </div>
  )
}

// ref: 36cd3f6e1f9e
