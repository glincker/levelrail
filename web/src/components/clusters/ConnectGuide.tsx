import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import { cn } from '@/lib/utils'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { AGENT_SETTING } from './AgentConnectForm'
import { BetaBadge } from './BetaBadge'

export type ConnectMode =
  'token' | 'kubeconfig' | 'eks' | 'gke' | 'aks' | 'agent'

interface Card {
  id: 'eks' | 'gke' | 'aks' | 'any' | 'agent'
  mode: ConnectMode
  brand: BrandIconName | null
  setting: string | null
  beta: boolean
}

// The generic card needs no runtime setting, so it is the safe default.
const CARDS: readonly Card[] = [
  {
    id: 'eks',
    mode: 'eks',
    brand: 'amazon-eks',
    setting: 'k8s.eks_enabled',
    beta: true,
  },
  {
    id: 'gke',
    mode: 'gke',
    brand: 'google-cloud',
    setting: 'k8s.gke_enabled',
    beta: true,
  },
  {
    id: 'aks',
    mode: 'aks',
    brand: 'azure-aks',
    setting: 'k8s.aks_enabled',
    beta: true,
  },
  {
    id: 'any',
    mode: 'kubeconfig',
    brand: 'kubernetes',
    setting: null,
    beta: false,
  },
  {
    id: 'agent',
    mode: 'agent',
    brand: null,
    setting: AGENT_SETTING,
    beta: true,
  },
]

const CARD_SETTING_KEYS = CARDS.flatMap((c) => (c.setting ? [c.setting] : []))

const RECOMMENDED: Card['id'] = 'any'

export function ConnectGuide({
  onPick,
}: Readonly<{ onPick: (mode: ConnectMode) => void }>) {
  const { t } = useTranslation('clusters')
  const settings = useRuntimeSettings(CARD_SETTING_KEYS)

  const isOff = (key: string | null) =>
    key !== null &&
    settings.data !== undefined &&
    settings.data.settings.find((s) => s.key === key)?.value !== true

  return (
    <section
      aria-label={t('chooser.title')}
      className="flex flex-col gap-3 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-col gap-0.5">
        <h2 className="text-sm font-semibold">{t('chooser.title')}</h2>
        <p className="text-xs text-muted-foreground">{t('chooser.intro')}</p>
      </div>
      <ul className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
        {CARDS.map((c) => (
          <li key={c.id}>
            <button
              type="button"
              onClick={() => {
                onPick(c.mode)
              }}
              className={cn(
                'flex h-full w-full items-start gap-3 rounded-md border bg-background p-3 text-left text-sm transition-colors hover:bg-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring motion-reduce:transition-none',
                c.id === RECOMMENDED ? 'border-primary' : 'border-border',
              )}
            >
              <span className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-md bg-muted">
                {c.brand ? (
                  <BrandIcon name={c.brand} className="size-5" />
                ) : (
                  <ServerGlassIcon size="1.3em" aria-hidden="true" />
                )}
              </span>
              <span className="flex min-w-0 flex-1 flex-col gap-1">
                <span className="flex flex-wrap items-center gap-x-2 gap-y-1 font-medium">
                  {t(`chooser.${c.id}.title`)}
                  {c.id === RECOMMENDED ? (
                    <span className="rounded bg-primary px-1.5 py-0.5 text-xs font-medium text-primary-foreground">
                      {t('chooser.recommended')}
                    </span>
                  ) : null}
                  {c.beta ? <BetaBadge /> : null}
                </span>
                <span className="text-xs text-muted-foreground">
                  {t(`chooser.${c.id}.description`)}
                </span>
                {c.id === 'any' ? (
                  <span className="text-xs">{t('chooser.any.hint')}</span>
                ) : isOff(c.setting) ? (
                  <span className="text-xs text-muted-foreground">
                    {t('chooser.turnOnInSettings')}
                  </span>
                ) : null}
              </span>
            </button>
          </li>
        ))}
      </ul>
    </section>
  )
}
