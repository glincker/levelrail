import { isHeld } from '../../lib/heldAction'
import { PendingApprovalNotice } from '../PendingApprovalNotice'
import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { LiftCheck } from '@/components/ui/lift-check'
import { cn } from '@/lib/utils'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useUiMode } from '../../hooks/useUiMode'
import { SAMPLE_TEMPLATE_ID } from '../../lib/firstApp'
import { formatBytes } from '../../lib/format'
import { modeSuggestionQueryOptions } from '../../queries/modeSuggestion'
import {
  useDeployServiceTemplateNow,
  useServiceTemplate,
} from '../../queries/serviceTemplates'
import { TemplateLogoTile } from '../TemplateLogoTile'
import { useOnboardingFlow } from './onboardingContext'
import {
  READY_APPS,
  READY_GROUPS,
  groupForMode,
  mainService,
  type ReadyGroup,
} from './readyApps'

/** ReadyAppPicker deploys one catalog app with its defaults; an app that needs answers opens its own page. */
export function ReadyAppPicker({
  onDeployed,
}: {
  onDeployed: (name: string) => void
}) {
  const { t } = useTranslation('onboarding')
  const { setDraft } = useOnboardingFlow()
  const { mode } = useUiMode()
  const detected = useQuery(modeSuggestionQueryOptions(useIsRoot())).data?.mode
  const deploy = useDeployServiceTemplateNow()
  const [pickedGroup, setGroup] = useState<ReadyGroup | null>(null)
  const [pickedApp, setApp] = useState<string | null>(null)
  const group = pickedGroup ?? groupForMode(mode ?? detected)
  const apps = [
    ...READY_APPS[group],
    { id: SAMPLE_TEMPLATE_ID, name: t('ready.sample') },
  ]
  const chosen = apps.find((a) => a.id === pickedApp) ?? READY_APPS[group][0]
  const detail = useServiceTemplate(chosen?.id ?? '')
  if (!chosen) return null
  const needsAnswers = detail.data?.requires_configuration === true

  const start = () => {
    deploy.mutate(chosen.id, {
      onSuccess: (result) => {
        const base = chosen.id
        onDeployed(mainService(base, result.services)?.name ?? result.app_id)
      },
    })
  }

  return (
    <div className="space-y-4">
      <div
        role="group"
        aria-label={t('ready.groupLabel')}
        className="flex flex-wrap gap-1.5"
      >
        {READY_GROUPS.map((g) => (
          <button
            key={g}
            type="button"
            aria-pressed={g === group}
            disabled={deploy.isPending}
            onClick={() => {
              setGroup(g)
              setApp(null)
              setDraft({ template: undefined, app: undefined })
              deploy.reset()
            }}
            className={cn(
              'h-9 rounded-full px-4 text-sm font-medium transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/50 motion-reduce:transition-none',
              g === group
                ? 'bg-foreground text-background'
                : 'bg-foreground/6 text-foreground hover:bg-foreground/12',
            )}
          >
            {t(`ready.group.${g}`)}
          </button>
        ))}
      </div>
      <fieldset className="border-0 p-0" disabled={deploy.isPending}>
        <legend className="sr-only">{t('ready.appLabel')}</legend>
        <div className="grid gap-3 sm:grid-cols-2">
          {apps.map((a) => {
            const selected = a.id === chosen.id
            return (
              <label
                key={a.id}
                data-selected={selected}
                className="glinr-lift flex cursor-pointer items-center gap-3 p-3 pr-9 has-focus-visible:ring-3 has-focus-visible:ring-ring/50"
              >
                <input
                  type="radio"
                  name="onboarding-ready-app"
                  className="sr-only"
                  checked={selected}
                  onChange={() => {
                    setApp(a.id)
                    setDraft({ template: a.id, app: a.id })
                    deploy.reset()
                  }}
                />
                {selected ? <LiftCheck /> : null}
                <TemplateLogoTile id={a.id} name={a.name} size="lg" />
                <span className="min-w-0">
                  <span className="block text-base font-semibold">
                    {a.name}
                  </span>
                  <span className="block text-sm text-muted-foreground">
                    {t(`ready.hint.${a.id}`)}
                  </span>
                </span>
              </label>
            )
          })}
        </div>
      </fieldset>
      {detail.data?.slogan ? (
        <div className="space-y-2 rounded-2xl bg-foreground/4 px-4 py-3">
          <p className="text-base">{detail.data.slogan}</p>
          <ul className="flex flex-wrap gap-x-4 gap-y-1 text-sm text-muted-foreground">
            {detail.data.recommended_memory_bytes ? (
              <li>
                {t('ready.fact.memory', {
                  size: formatBytes(detail.data.recommended_memory_bytes),
                })}
              </li>
            ) : null}
            {detail.data.has_volume ? <li>{t('ready.fact.volume')}</li> : null}
            {detail.data.needs_database ? (
              <li>{t('ready.fact.database')}</li>
            ) : null}
            {detail.data.license?.spdx ? (
              <li>
                {t('ready.fact.license', { name: detail.data.license.spdx })}
              </li>
            ) : null}
          </ul>
        </div>
      ) : null}
      {isHeld(deploy.error) ? (
        <PendingApprovalNotice />
      ) : deploy.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {t('ready.failed', { message: deploy.error.message })}
        </p>
      ) : null}
      <div className="flex flex-wrap items-center gap-3">
        {needsAnswers ? (
          <>
            <Link
              to="/templates/$id"
              params={{ id: chosen.id }}
              className={buttonVariants()}
            >
              {t('ready.configure', { name: chosen.name })}
              <ArrowRightGlassIcon aria-hidden="true" />
            </Link>
            <span className="text-sm text-muted-foreground">
              {t('ready.configureHint')}
            </span>
          </>
        ) : (
          <Button type="button" disabled={deploy.isPending} onClick={start}>
            {deploy.isPending
              ? t('ready.deploying', { name: chosen.name })
              : deploy.isError
                ? t('ready.retry')
                : t('ready.deploy', { name: chosen.name })}
          </Button>
        )}
        <Link
          to="/templates"
          className={buttonVariants({ variant: 'link', className: 'px-0' })}
        >
          {t('ready.all')}
        </Link>
      </div>
    </div>
  )
}

// ref: fe56b4648566
