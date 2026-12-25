import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { useAbilities } from '../../hooks/useAbilities'
import { VERDICT_TONE, type DomainVerdict } from '../../lib/statusDomain'
import type { StatusSettingId } from '../../lib/statusPageSettingsIndex'
import {
  useSaveStatusPageSettings,
  type StatusPageSettings,
} from '../../queries/statusPage'
import { StatusPill } from '../kit/StatusPill'
import type { Tone } from '../kit/tone'
import { CopyRow } from './CopyRow'
import { Gate } from './Gate'
import { useDomainUrl } from '../overview/useAppUrl'
import { serverUrl, useServerBase } from '../../lib/serverAddress'

interface SetupStep {
  id: StatusSettingId
  label: string
  done: boolean
}

export function StatusHero({
  settings,
  componentCount,
  verdict,
  domainUrl,
  polling,
  onOpen,
}: {
  settings: StatusPageSettings
  componentCount: number
  verdict: DomainVerdict | null
  domainUrl?: string
  polling: boolean
  onOpen: (id: StatusSettingId) => void
}) {
  const { t } = useTranslation('statusPage')
  const { t: kit } = useTranslation('settingsKit')
  const { can } = useAbilities()
  const save = useSaveStatusPageSettings()
  const toUrl = useDomainUrl()
  const host = settings.custom_domain
  const domainLive = host !== '' && verdict === 'live'
  const { base } = useServerBase()
  const path = serverUrl(base, settings.public_path ?? '/public/status')
  const link = domainLive ? (domainUrl ?? toUrl(host)) : path

  let tone: Tone = 'success'
  let headline = domainLive ? t('hero.liveAt', { where: host }) : t('hero.live')
  if (!settings.enabled) {
    tone = 'neutral'
    headline = t('hero.off')
  } else if (host && verdict && verdict !== 'live') {
    tone = VERDICT_TONE[verdict]
    headline = t('hero.domainPending', {
      host,
      state: t(`verdict.${verdict}`),
    })
  }

  const steps: SetupStep[] = [
    {
      id: 'sp.components',
      label: kit('sp.components.title'),
      done: componentCount > 0,
    },
    {
      id: 'sp.branding',
      label: kit('sp.branding.title'),
      done: Boolean(settings.accent || settings.logo_url || settings.about),
    },
    { id: 'sp.domain', label: kit('sp.domain.title'), done: domainLive },
    { id: 'sp.publish', label: t('value.published'), done: settings.enabled },
  ]

  const setEnabled = (enabled: boolean) => {
    save.mutate({ ...settings, enabled })
  }

  return (
    <section
      aria-label={t('hero.label')}
      className="space-y-3 rounded-lg border border-border bg-card p-4"
    >
      <div className="flex flex-wrap items-center gap-3">
        <p
          role="status"
          className="flex min-w-0 flex-1 basis-56 flex-wrap items-center gap-2"
        >
          <StatusPill
            tone={tone}
            label={t(settings.enabled ? 'value.published' : 'value.off')}
            live={polling}
          />
          <span className="text-sm font-semibold break-all">{headline}</span>
        </p>
        {settings.enabled ? (
          <>
            {host && verdict && verdict !== 'live' ? (
              <Button
                type="button"
                size="sm"
                onClick={() => {
                  onOpen('sp.domain')
                }}
              >
                {t('hero.fixDomain')}
              </Button>
            ) : null}
            <a
              href={link}
              target="_blank"
              rel="noopener noreferrer"
              className={buttonVariants({ size: 'sm', variant: 'outline' })}
            >
              {t('hero.open')}
              <ExternalLinkGlassIcon size="1.2em" aria-hidden="true" />
            </a>
            {can('write') ? (
              <ConfirmAction
                trigger={(open) => (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    disabled={save.isPending}
                    onClick={open}
                  >
                    {t('hero.unpublish')}
                  </Button>
                )}
                title={t('hero.unpublishTitle')}
                consequences={[t('hero.unpublishWarn')]}
                confirmLabel={t('hero.unpublish')}
                onConfirm={(close) => {
                  close()
                  setEnabled(false)
                }}
              />
            ) : null}
          </>
        ) : (
          <Gate reason={can('write') ? null : t('perm.write')}>
            {({ disabled, describedBy }) => (
              <Button
                type="button"
                size="sm"
                aria-describedby={describedBy}
                disabled={disabled || save.isPending}
                onClick={() => {
                  setEnabled(true)
                }}
              >
                {t('hero.publish')}
              </Button>
            )}
          </Gate>
        )}
      </div>
      {save.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {save.error.message}{' '}
          <button
            type="button"
            className="underline underline-offset-2"
            onClick={() => {
              onOpen('sp.domain')
            }}
          >
            {t('domain.change')}
          </button>
        </p>
      ) : null}
      {settings.enabled ? (
        <CopyRow label={t('links.page')} value={link} />
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-xs text-muted-foreground">
          {t('hero.setup', {
            done: steps.filter((s) => s.done).length,
            total: steps.length,
          })}
        </span>
        {steps.map((s) => (
          <Button
            key={s.id}
            type="button"
            size="sm"
            variant="outline"
            className={s.done ? '' : 'border-dashed'}
            aria-label={t(s.done ? 'hero.stepDone' : 'hero.stepTodo', {
              step: s.label,
            })}
            onClick={() => {
              onOpen(s.id)
            }}
          >
            {s.done ? <CheckGlassIcon size="1.2em" aria-hidden="true" /> : null}
            {s.label}
          </Button>
        ))}
      </div>
    </section>
  )
}

// ref: 92a48cc9ec43
