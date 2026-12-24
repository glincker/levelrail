import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon, CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { formatTime } from '../lib/formatDate'
import { useCoreStatus, type EngineState } from '../queries/coreStatus'

const TONE: Record<EngineState, string> = {
  builtin: 'text-muted-foreground',
  starting: 'text-muted-foreground',
  active: 'text-tone-success',
  frozen: 'text-tone-warning',
  incompatible: 'text-tone-warning',
  verification_failed: 'text-tone-danger',
}

// Compact status of the decision engine; the banner shows only when decisions are paused on a multi-node install.
export function DecisionEngineChip() {
  const { t } = useTranslation('common', { useSuspense: false })
  const { data } = useCoreStatus()
  if (!data) {
    return null
  }
  const Icon =
    data.engine === 'active' || data.engine === 'builtin'
      ? CircleCheckGlassIcon
      : CircleAlertGlassIcon
  const label = t(`decisionEngine.state.${data.engine}`)
  const services = data.services ?? []
  const version = data.engine_version
    ? t('decisionEngine.version', { version: data.engine_version })
    : ''
  return (
    <>
      <span
        className="inline-flex items-center gap-1.5 rounded-md bg-foreground/5 px-2 py-1 text-xs"
        title={t('decisionEngine.protocol', {
          version: `${data.protocol_version}.${data.protocol_minor ?? 0}`,
        })}
      >
        <Icon className={TONE[data.engine]} size="1.2em" />
        <span className="font-medium">{t('decisionEngine.label')}</span>
        <span>{label}</span>
        {version ? (
          <span className="text-muted-foreground">{version}</span>
        ) : null}
      </span>
      {services.length > 0 ? (
        <ul
          className="mt-2 flex flex-col gap-1 text-xs text-muted-foreground"
          aria-label={t('decisionEngine.usage.label')}
        >
          {services.map((svc) => (
            <li
              key={svc.name}
              className="flex flex-wrap items-center gap-x-3 gap-y-0.5"
            >
              <span className="font-medium text-foreground">{svc.name}</span>
              <span>
                {t('decisionEngine.usage.engine', {
                  count: svc.served_by_engine,
                })}
              </span>
              <span>
                {t('decisionEngine.usage.fellBack', { count: svc.fell_back })}
              </span>
              <span>
                {t('decisionEngine.usage.refused', { count: svc.refused })}
              </span>
              {svc.last_decision_at ? (
                <time dateTime={svc.last_decision_at}>
                  {t('decisionEngine.usage.last', {
                    time: formatTime(svc.last_decision_at),
                  })}
                </time>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      {data.warnings?.length ? (
        <Alert className="mt-2">
          <CircleAlertGlassIcon className="text-tone-warning" size="1.4em" />
          <AlertTitle>{t('decisionEngine.warnings.title')}</AlertTitle>
          <AlertDescription>
            <ul>
              {data.warnings.map((w) => (
                <li key={w}>{w}</li>
              ))}
            </ul>
          </AlertDescription>
        </Alert>
      ) : null}
      {data.engine === 'frozen' && data.multi_node ? (
        <Alert className="mt-2">
          <CircleAlertGlassIcon className="text-tone-warning" size="1.4em" />
          <AlertTitle>{t('decisionEngine.frozen.title')}</AlertTitle>
          <AlertDescription>{t('decisionEngine.frozen.body')}</AlertDescription>
        </Alert>
      ) : null}
    </>
  )
}

// ref: e415ed0e2d2d
