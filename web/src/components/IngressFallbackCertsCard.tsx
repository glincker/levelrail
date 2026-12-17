import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../hooks/useIsRoot'
import {
  useResetRuntimeSetting,
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '../queries/runtimeSettings'
import { SettingRow } from './settingsKit/SettingRow'

export const FALLBACK_CERTS_SETTING = 'ingress.fallback_certs'

// Applies immediately (stored runtime setting), so it sits outside the
// card's Save form.
export function IngressFallbackCertsCard() {
  const { t } = useTranslation('ingressProtection')
  const isRoot = useIsRoot()
  const { data } = useRuntimeSettings([FALLBACK_CERTS_SETTING])
  const save = useSetRuntimeSetting()
  const reset = useResetRuntimeSetting()
  const setting = data?.settings.find((s) => s.key === FALLBACK_CERTS_SETTING)
  if (!setting) return null
  const value = String(setting.value)
  const busy = save.isPending || reset.isPending
  const failed = (err: Error) => {
    toast.add({
      title: t('fallbackCerts.failed'),
      description: err.message,
      type: 'error',
    })
  }

  return (
    <SettingRow
      id="fallback-certs"
      label={t('fallbackCerts.label')}
      htmlFor="fallback-certs-select"
      hint={t('fallbackCerts.hint')}
      info={
        <div className="space-y-1.5">
          <p>{t('fallbackCerts.helper')}</p>
          {setting.source === 'env' ? (
            <p>{t('fallbackCerts.envHint', { env: setting.env })}</p>
          ) : null}
        </div>
      }
      status={
        <Badge
          variant={
            setting.source === 'saved'
              ? 'info'
              : setting.source === 'env'
                ? 'accent'
                : 'muted'
          }
        >
          {t(`fallbackCerts.source.${setting.source}`)}
        </Badge>
      }
      control={
        <>
          {isRoot && setting.source === 'saved' ? (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={busy}
              onClick={() => {
                reset.mutate(
                  { key: setting.key },
                  {
                    onSuccess: () => {
                      toast.add({
                        title: t('fallbackCerts.resetDone'),
                        type: 'success',
                      })
                    },
                    onError: failed,
                  },
                )
              }}
            >
              {t('fallbackCerts.reset')}
            </Button>
          ) : null}
          <Select
            value={value}
            disabled={!isRoot || busy}
            onValueChange={(next) => {
              if (next === null || next === value) return
              save.mutate(
                { key: setting.key, value: next },
                {
                  onSuccess: () => {
                    toast.add({
                      title: t('fallbackCerts.saved'),
                      type: 'success',
                    })
                  },
                  onError: failed,
                },
              )
            }}
          >
            <SelectTrigger
              id="fallback-certs-select"
              size="sm"
              aria-label={t('fallbackCerts.label')}
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {(setting.allowed_strings ?? ['eager', 'lazy']).map((word) => (
                <SelectItem key={word} value={word}>
                  {t(`fallbackCerts.options.${word}`, { defaultValue: word })}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </>
      }
    />
  )
}
