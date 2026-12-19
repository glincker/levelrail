import { useRef, useState, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { optionCardClass } from '@/components/ui/option-card'
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import { cn } from '@/lib/utils'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { AGENT_SETTING, SETTINGS_HREF } from './AgentConnectForm'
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
    brand: 'k3s',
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
  const [active, setActive] = useState<Card['id']>(RECOMMENDED)
  const refs = useRef<Record<string, HTMLButtonElement | null>>({})

  const isOff = (key: string | null) =>
    key !== null &&
    settings.data !== undefined &&
    settings.data.settings.find((s) => s.key === key)?.value !== true

  // Arrow keys move the single tab stop, like a native radio group.
  function onKeyDown(e: KeyboardEvent, index: number) {
    const step =
      e.key === 'ArrowRight' || e.key === 'ArrowDown'
        ? 1
        : e.key === 'ArrowLeft' || e.key === 'ArrowUp'
          ? -1
          : 0
    if (step === 0) return
    e.preventDefault()
    const next = CARDS[(index + step + CARDS.length) % CARDS.length]
    if (!next) return
    setActive(next.id)
    refs.current[next.id]?.focus()
  }

  return (
    <section aria-label={t('chooser.title')} className="flex flex-col gap-3">
      <div className="flex flex-col gap-0.5">
        <h2 className="text-base font-semibold">{t('chooser.title')}</h2>
        <p className="text-xs text-muted-foreground">{t('chooser.intro')}</p>
      </div>
      <ul
        role="radiogroup"
        aria-label={t('chooser.title')}
        className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3"
      >
        {CARDS.map((c, i) => (
          <li
            key={c.id}
            role="presentation"
            className={cn(
              'flex flex-col',
              optionCardClass(c.id === active, 'h-full'),
            )}
          >
            <button
              type="button"
              role="radio"
              aria-checked={c.id === active}
              tabIndex={c.id === active ? 0 : -1}
              ref={(el) => {
                refs.current[c.id] = el
              }}
              onFocus={() => {
                setActive(c.id)
              }}
              onKeyDown={(e) => {
                onKeyDown(e, i)
              }}
              onClick={() => {
                onPick(c.mode)
              }}
              className="flex w-full flex-1 items-start gap-3 rounded-container p-3 text-left text-sm outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-state-accent"
            >
              <span className="mt-0.5 grid size-9 shrink-0 place-items-center rounded-full bg-card shadow-(--glinr-elev-2)">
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
                    <Badge variant="accent">{t('chooser.recommended')}</Badge>
                  ) : null}
                  {c.beta ? <BetaBadge /> : null}
                </span>
                <span className="text-xs text-muted-foreground">
                  {t(`chooser.${c.id}.description`)}
                </span>
                {c.id === 'any' ? (
                  <span className="text-xs">{t('chooser.any.hint')}</span>
                ) : null}
              </span>
            </button>
            {isOff(c.setting) ? (
              <a
                href={SETTINGS_HREF}
                className="mr-3 mb-3 ml-15 w-fit rounded-full bg-tone-warning-soft px-2 py-0.5 text-xs text-tone-warning outline-none focus-visible:ring-2 focus-visible:ring-state-accent"
              >
                {t('chooser.turnOnInSettings')}
              </a>
            ) : null}
          </li>
        ))}
      </ul>
    </section>
  )
}
