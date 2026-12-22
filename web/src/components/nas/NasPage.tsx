import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { StatusBadge } from '@/components/ui/status-badge'
import { cn } from '@/lib/utils'
import { backupTargetListQueryOptions } from '../../queries/backupTargets'
import { useDeleteNasSnmp, useNasHealth, useNasHosts } from '../../queries/nas'
import { networkShareListQueryOptions } from '../../queries/networkShares'
import { BrandIcon } from '../BrandIcon'
import { PageBanner } from '../PageBanner'
import { TONE } from '../kit/tone'
import { NasConnectDialog } from './NasConnectDialog'
import { NasHealthPanel } from './NasHealthPanel'
import { NasUsedBy } from './NasUsedBy'
import { dsmUrl, knownHosts, LEVEL_TONE, overallLevel } from './nasModel'

export function NasPage({
  host,
  onSelect,
}: Readonly<{ host?: string; onSelect: (host: string) => void }>) {
  const { t, i18n } = useTranslation('nas')
  const monitored = useNasHosts()
  const shares = useQuery(networkShareListQueryOptions())
  const targets = useQuery(backupTargetListQueryOptions())
  const [dialog, setDialog] = useState<'add' | 'edit' | null>(null)
  const [removing, setRemoving] = useState(false)
  const remove = useDeleteNasSnmp()

  const hosts = knownHosts(monitored.data ?? [], shares.data ?? [])
  const selected = host && hosts.includes(host) ? host : hosts[0]
  const current = monitored.data?.find((h) => h.host === selected)
  const health = useNasHealth(selected ?? '', Boolean(current))
  const level = overallLevel(health.data, health.isError)
  const tone = TONE[LEVEL_TONE[level]]
  const system = health.data?.system
  const loading = monitored.isPending || shares.isPending

  let summary = t(`verdict.${level}`)
  if (!current) summary = t(monitored.isError ? 'notLoaded' : 'notConnected')
  else if (health.isPending) summary = t('checking')
  else if (health.isError) summary = health.error.message
  else if (!health.data.reachable) summary = health.data.message ?? summary

  return (
    <div className="mx-auto flex w-full max-w-(--glinr-content-max) min-w-0 flex-col gap-(--glinr-page-gap)">
      <PageBanner
        size="compact"
        titleKey="nas:title"
        descriptionKey="nas:description"
        action={
          <Button onClick={() => setDialog('add')}>{t('connectNas')}</Button>
        }
      />

      {hosts.length > 1 ? (
        <div
          role="group"
          aria-label={t('hosts')}
          className="flex flex-wrap gap-2"
        >
          {hosts.map((h) => (
            <Button
              key={h}
              size="sm"
              variant={h === selected ? 'secondary' : 'ghost'}
              aria-pressed={h === selected}
              onClick={() => onSelect(h)}
            >
              {h}
            </Button>
          ))}
        </div>
      ) : null}

      {!selected ? (
        <p className="text-sm text-muted-foreground">
          {loading
            ? t('checking')
            : monitored.isError
              ? monitored.error.message
              : t('empty')}
        </p>
      ) : (
        <>
          <section
            aria-label={selected}
            aria-busy={health.isFetching}
            className={cn(
              'flex flex-wrap items-center gap-3 rounded-xl border p-4',
              tone.soft,
              tone.border,
            )}
          >
            <BrandIcon
              name="synology"
              className="h-10 w-16 shrink-0 max-sm:w-12"
            />
            <div className="min-w-0 flex-1 basis-40">
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="font-semibold break-all">{selected}</h2>
                <StatusBadge
                  tone={LEVEL_TONE[level]}
                  label={t(`level.${level}`)}
                />
              </div>
              <p role="status" className="text-sm">
                {summary}
              </p>
              {health.data?.reachable ? (
                <p className="text-xs text-muted-foreground tabular-nums">
                  {[
                    system?.model,
                    system?.version,
                    system?.temperature_c ? `${system.temperature_c} °C` : null,
                    t('checkedAt', {
                      time: new Date(health.data.checked_at).toLocaleTimeString(
                        i18n.language,
                      ),
                    }),
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </p>
              ) : null}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {current ? (
                <>
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={health.isFetching}
                    onClick={() => void health.refetch()}
                  >
                    {t('refresh')}
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => setDialog('edit')}
                  >
                    {t('edit')}
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => setRemoving(true)}
                  >
                    {t('remove.action')}
                  </Button>
                </>
              ) : monitored.isError ? null : (
                <Button size="sm" onClick={() => setDialog('edit')}>
                  {t('readHealth')}
                </Button>
              )}
              <a
                href={dsmUrl(selected)}
                target="_blank"
                rel="noreferrer noopener"
                className={buttonVariants({ variant: 'outline', size: 'sm' })}
              >
                {t('openDsm')}
                <ExternalLinkGlassIcon aria-hidden="true" className="size-4" />
              </a>
            </div>
          </section>
          {current && health.data && !health.isError ? (
            <NasHealthPanel health={health.data} />
          ) : null}
          <NasUsedBy
            shares={shares.data?.filter(
              (s) => s.host.trim().toLowerCase() === selected,
            )}
            targets={targets.data}
          />
        </>
      )}

      {dialog ? (
        <NasConnectDialog
          host={dialog === 'edit' ? (selected ?? '') : ''}
          current={dialog === 'edit' ? current : undefined}
          onClose={() => setDialog(null)}
          onSaved={onSelect}
        />
      ) : null}
      <ConfirmDialog
        open={removing}
        onOpenChange={setRemoving}
        title={t('remove.title')}
        description={t('remove.body')}
        confirmLabel={t('remove.action')}
        tone="destructive"
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          remove.mutate(selected ?? '', {
            onSuccess: () => setRemoving(false),
          })
        }}
      />
    </div>
  )
}
