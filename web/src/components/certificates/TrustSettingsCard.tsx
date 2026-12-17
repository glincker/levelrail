import { useTranslation } from 'react-i18next'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import {
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '../../queries/runtimeSettings'

const TOGGLES = [
  { key: 'tls.trust.inject_into_builds', id: 'builds' },
  { key: 'tls.trust.push_to_agents', id: 'agents' },
] as const

const KEYS = TOGGLES.map((s) => s.key)

// What the trusted CAs apply to, with the two switches that widen or narrow it.
export function TrustSettingsCard() {
  const { t } = useTranslation('trustedCas')
  const { data } = useRuntimeSettings(KEYS)
  const save = useSetRuntimeSetting()

  return (
    <section
      aria-label={t('applies.title')}
      className="space-y-3 rounded-lg border border-border bg-card px-4 py-3"
    >
      <p className="text-sm text-muted-foreground">{t('applies.body')}</p>
      <div className="flex flex-wrap gap-x-8 gap-y-2">
        {TOGGLES.map((toggle) => {
          const setting = data?.settings.find((s) => s.key === toggle.key)
          if (!setting) return null
          return (
            <div key={toggle.key} className="flex items-center gap-2 text-sm">
              <Switch
                id={`trust-${toggle.id}`}
                checked={setting.value === true}
                disabled={save.isPending}
                onCheckedChange={(next) => {
                  save.mutate(
                    { key: toggle.key, value: next },
                    {
                      onSuccess: () => {
                        toast.add({
                          title: t('applies.saved'),
                          type: 'success',
                        })
                      },
                      onError: (error) => {
                        toast.add({
                          title: t('applies.saveFailed'),
                          description: error.message,
                          type: 'error',
                        })
                      },
                    },
                  )
                }}
              />
              <label htmlFor={`trust-${toggle.id}`}>
                {t(`applies.${toggle.id}`)}
              </label>
              <code className="text-xs text-muted-foreground">
                {toggle.key}
              </code>
            </div>
          )
        })}
      </div>
    </section>
  )
}

// ref: 65cee18ce57c
