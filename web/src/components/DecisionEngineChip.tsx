import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon, CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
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
  const version = data.engine_version
    ? t('decisionEngine.version', { version: data.engine_version })
    : ''
  return (
    <>
      <span
        className="inline-flex items-center gap-1.5 rounded-md border px-2 py-1 text-xs"
        title={t('decisionEngine.protocol', { version: data.protocol_version })}
      >
        <Icon className={TONE[data.engine]} size="1.2em" />
        <span className="font-medium">{t('decisionEngine.label')}</span>
        <span>{label}</span>
        {version ? (
          <span className="text-muted-foreground">{version}</span>
        ) : null}
      </span>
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
