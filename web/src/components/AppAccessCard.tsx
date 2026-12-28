import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Link } from '@tanstack/react-router'
import { Button, buttonVariants } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import {
  useCheckExposure,
  usePreviewExposure,
  useSetExposure,
  type ExposureCheck,
  type ExposurePlan,
  type ProbeTarget,
} from '../queries/appExposure'
import { useAppUrls, type NextAction } from '../queries/appUrls'
import { useStartApp } from '../queries/apps'
import { useIsStaticSite } from '../queries/staticSites'
import { StaticReach } from './appAccess/StaticReach'
import { ReachAdvanced } from './appAccess/ReachAdvanced'
import { ReachHero } from './appAccess/ReachHero'
import { ReachRow } from './appAccess/ReachRow'
import { TemporaryAddress } from './appAccess/TemporaryAddress'
import {
  deriveReach,
  type ReachAddress,
  type ReachModel,
} from './appAccess/reachModel'

function probeFor(
  addr: ReachAddress,
  check?: ExposureCheck,
): ProbeTarget | undefined {
  if (!check || !addr.href) return undefined
  const href = addr.href
  return check.targets.find((t) => t.url.startsWith(href))
}

// The container probe gates the rest, so its failure explains the hero too.
function heroProbeFor(
  addr: ReachAddress,
  check?: ExposureCheck,
): ProbeTarget | undefined {
  const own = probeFor(addr, check)
  if (own) return own
  const base = check?.targets.find((t) => t.kind === 'container')
  return base && !base.ok ? base : undefined
}

function isBackup(a: ReachAddress): boolean {
  return a.kind === 'domain' && (a.automatic || a.via === 'auto_dns')
}

// A domain that fails its check gives way to the automatic address when that
// one answers, so Open does not lead nowhere.
function preferAnswering(
  model: ReachModel,
  check?: ExposureCheck,
): ReachModel & { domainDown: boolean } {
  const { hero } = model
  const backup = model.others.find(isBackup)
  if (
    !hero ||
    !backup ||
    hero.kind !== 'domain' ||
    isBackup(hero) ||
    probeFor(hero, check)?.ok !== false ||
    !probeFor(backup, check)?.ok
  ) {
    return { ...model, domainDown: false }
  }
  return {
    ...model,
    hero: backup,
    others: [hero, ...model.others.filter((o) => o !== backup)],
    domainDown: true,
  }
}

function AllowDialog({
  appName,
  plan,
  onClose,
}: {
  appName: string
  plan: ExposurePlan | null
  onClose: () => void
}) {
  const { t } = useTranslation('appAccess')
  const { t: tx } = useTranslation('appExposure')
  const apply = useSetExposure(appName)
  const lines = plan
    ? [
        ...plan.changes.map((c) =>
          t('allow.change', {
            what: tx(`change.${c.kind}`, { defaultValue: c.kind }),
            from: c.from ?? '',
            to: c.to ?? '',
          }),
        ),
        ...(plan.warnings ?? []).map((w) =>
          t(`allow.${w}`, { defaultValue: w }),
        ),
        ...(plan.recreates ? [t('allow.recreates')] : []),
      ]
    : []
  return (
    <ConfirmDialog
      open={plan !== null}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      title={t('allow.title')}
      description={
        plan && plan.changes.length === 0
          ? t('allow.none')
          : t('allow.description')
      }
      consequences={lines}
      confirmLabel={t('allow.confirm')}
      pendingLabel={t('allow.pending')}
      pending={apply.isPending}
      error={apply.error?.message ?? null}
      onConfirm={() =>
        apply.mutate(
          { mode: 'direct' },
          {
            onSuccess: () => {
              toast.add({
                title: t('allow.done'),
                description: t('allow.doneDescription'),
                type: 'success',
              })
              onClose()
            },
          },
        )
      }
    />
  )
}

function NextActionButton({
  action,
  appName,
  onAllow,
}: {
  action: NextAction
  appName: string
  onAllow: () => void
}) {
  const { t } = useTranslation('appAccess')
  const start = useStartApp()
  const look = { size: 'sm', variant: 'outline' } as const
  const label = t(`next.${action}`)
  switch (action) {
    case 'start_app':
      return (
        <Button
          {...look}
          disabled={start.isPending}
          onClick={() => start.mutate(appName)}
        >
          {label}
        </Button>
      )
    case 'open_on_network':
      return (
        <Button {...look} onClick={onAllow}>
          {label}
        </Button>
      )
    case 'turn_on_names':
    case 'set_apps_domain':
      return (
        <Link
          to="/settings/platform/addresses"
          className={buttonVariants(look)}
        >
          {label}
        </Link>
      )
    case 'publish_tunnel':
      return (
        <Link to="/settings/cloudflare-tunnel" className={buttonVariants(look)}>
          {label}
        </Link>
      )
    case 'add_domain':
      return (
        <Link
          to="/apps/$name/domains"
          params={{ name: appName }}
          className={buttonVariants(look)}
        >
          {label}
        </Link>
      )
  }
}

/** Where this app can be reached right now, best address first. */
export function AppAccessCard({ appName }: { appName: string }) {
  const { t } = useTranslation('appAccess')
  const { data, isError, isPending, refetch } = useAppUrls(appName)
  const isStatic = useIsStaticSite(appName)
  const check = useCheckExposure(appName)
  const preview = usePreviewExposure(appName)
  const [plan, setPlan] = useState<ExposurePlan | null>(null)
  const autoChecked = useRef(false)
  const { mutate: runCheck } = check
  const canCheck = Boolean(!isStatic && data?.running && data.local_node)

  useEffect(() => {
    if (!canCheck || autoChecked.current) return
    autoChecked.current = true
    runCheck()
  }, [canCheck, runCheck])

  const askAllow = () =>
    preview.mutate(
      { mode: 'direct' },
      {
        onSuccess: setPlan,
        onError: (e) => toast.add({ title: e.message, type: 'error' }),
      },
    )

  const model = data
    ? preferAnswering(deriveReach(data, check.data?.targets), check.data)
    : null
  const backup =
    model?.hero?.kind === 'domain' && !isBackup(model.hero)
      ? model.others.find(isBackup)
      : undefined
  const next = data?.next_action ? (
    <NextActionButton
      action={data.next_action}
      appName={appName}
      onAllow={askAllow}
    />
  ) : null
  const row = (addr: ReachAddress) => (
    <ReachRow
      key={addr.key}
      addr={addr}
      appName={appName}
      probe={probeFor(addr, check.data)}
      testing={check.isPending}
      running={model?.running}
      onTest={() => check.mutate()}
      onAllow={askAllow}
    />
  )

  return (
    <Card size="sm" aria-label={t('title')}>
      <CardHeader className="pb-0">
        <CardTitle className="text-sm">{t('title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-2">
        {isPending ? (
          <div className="space-y-2" aria-hidden="true">
            {Array.from({ length: 3 }, (_, i) => (
              <Skeleton key={i} className="h-10 w-full" />
            ))}
          </div>
        ) : isStatic && data && !isError ? (
          <StaticReach appName={appName} urls={data} />
        ) : isError || !model ? (
          <Alert variant="destructive">
            <AlertDescription className="flex flex-wrap items-center gap-2">
              {t('errors.load')}
              <Button
                size="sm"
                variant="outline"
                onClick={() => void refetch()}
              >
                {t('errors.retry')}
              </Button>
            </AlertDescription>
          </Alert>
        ) : (
          <>
            {model.hero ? (
              <ReachHero
                addr={model.hero}
                appName={appName}
                running={model.running}
                probe={heroProbeFor(model.hero, check.data)}
                checking={check.isPending}
                onRecheck={() => check.mutate()}
                onAllow={askAllow}
                next={next}
              />
            ) : null}
            {model.hero ? null : (
              <p className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                <span>{t('noAddress')}</span>
                {next ?? (
                  <Link
                    to="/apps/$name/domains"
                    params={{ name: appName }}
                    className={buttonVariants({
                      variant: 'outline',
                      size: 'xs',
                    })}
                  >
                    {t('addDomain')}
                  </Link>
                )}
              </p>
            )}
            {model.hero ? null : (
              <TemporaryAddress
                appName={appName}
                temporary={false}
                ownDomain={false}
              />
            )}
            {model.demoted ? (
              <p className="text-xs text-muted-foreground">
                {t('advanced.autoDown')}
              </p>
            ) : null}
            {model.promoted ? (
              <p className="text-xs text-muted-foreground">
                {t('advanced.noPublic')}
              </p>
            ) : null}
            {model.domainDown ? (
              <p className="text-xs text-muted-foreground">
                {t('others.domainDown')}
              </p>
            ) : backup ? (
              <p className="text-xs text-muted-foreground">
                {t('others.backup', { address: backup.display })}
              </p>
            ) : null}
            {model.others.length > 0 ? (
              <section aria-label={t('others.title')}>
                <h3 className="sr-only">{t('others.title')}</h3>
                <ul className="divide-y divide-border">
                  {model.others.map(row)}
                </ul>
              </section>
            ) : null}
            <ReachAdvanced
              defaultOpen={model.autoExpand && model.hero !== null}
            >
              {model.advanced.map(row)}
            </ReachAdvanced>
          </>
        )}
      </CardContent>
      <AllowDialog
        appName={appName}
        plan={plan}
        onClose={() => setPlan(null)}
      />
    </Card>
  )
}
