import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { EllipsisGlassIcon, ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'
import { useBackupCoverage } from '../../queries/backupCoverage'
import { backupTargetListQueryOptions } from '../../queries/backupTargets'
import { useDeleteNasSnmp, useNasHealth, useNasHosts } from '../../queries/nas'
import { networkShareListQueryOptions } from '../../queries/networkShares'
import { PageBanner } from '../PageBanner'
import { BackupMap } from '../homelab/BackupMap'
import { buildLanes } from '../homelab/backupLanes'
import { nasProblems, type Problem } from '../homelab/homelabModel'
import { fixClass, ProblemLines, SQUARE } from '../homelab/ProblemLines'
import { StatusShape } from '../kit/StatusShape'
import { HostShares } from './HostShares'
import { NasChassis, VolumeGauges } from './NasChassis'
import { NasConnectDialog } from './NasConnectDialog'
import { NasHistoryCard } from './NasHistoryCard'
import { dsmUrl, knownHosts, LEVEL_STATE, overallLevel } from './nasModel'

export function NasPage({
  host,
  onSelect,
}: Readonly<{ host?: string; onSelect: (host: string) => void }>) {
  const { t, i18n } = useTranslation('nas')
  const monitored = useNasHosts()
  const shares = useQuery(networkShareListQueryOptions())
  const targets = useQuery(backupTargetListQueryOptions())
  const coverage = useBackupCoverage()
  const [dialog, setDialog] = useState<'add' | 'edit' | null>(null)
  const [removing, setRemoving] = useState(false)
  const remove = useDeleteNasSnmp()

  const hosts = knownHosts(monitored.data ?? [], shares.data ?? [])
  const selected = host && hosts.includes(host) ? host : hosts[0]
  const current = monitored.data?.find((h) => h.host === selected)
  const health = useNasHealth(selected ?? '', Boolean(current))
  const level = overallLevel(health.data, health.isError)
  // A failed read leaves old data behind, which must not be drawn as current.
  const reading = current && !health.isError ? health.data : undefined
  const system = reading?.system
  const hostShares = shares.data?.filter(
    (s) => s.host.trim().toLowerCase() === selected,
  )
  // This NAS's own lanes, plus whatever has no copy at all.
  const lanes = coverage.data
    ? buildLanes({
        coverage: coverage.data,
        targets: targets.data ?? [],
        shares: shares.data ?? [],
        levelOf: (h) => (h === selected ? level : undefined),
      })
        .filter((l) => l.host === selected || l.issue === 'unprotected')
        .sort(
          (a, z) => Number(z.host === selected) - Number(a.host === selected),
        )
    : []
  const loading = monitored.isPending || shares.isPending

  let summary = t(`verdict.${level}`)
  if (!current) summary = t(monitored.isError ? 'notLoaded' : 'notConnected')
  else if (health.isPending) summary = t('checking')
  else if (health.isError) summary = health.error.message
  else if (!health.data.reachable) summary = health.data.message ?? summary

  // Links to this page would go nowhere from here, so each fix opens the real control.
  const fixHere = (problem: Problem) => {
    if (problem.fix.kind !== 'nas') return undefined
    const className = fixClass(problem.severity)
    if (problem.key === 'notMonitored' || problem.key === 'unreachable') {
      return (
        <Button
          size="sm"
          variant="outline"
          className={className}
          onClick={() => setDialog('edit')}
        >
          {t(problem.key === 'notMonitored' ? 'readHealth' : 'checkSettings')}
        </Button>
      )
    }
    return (
      <a
        href={dsmUrl(problem.fix.host)}
        target="_blank"
        rel="noreferrer noopener"
        className={className}
      >
        {t('repairDsm')}
        <ExternalLinkGlassIcon aria-hidden="true" className="size-4" />
      </a>
    )
  }

  return (
    <div className="mx-auto flex w-full max-w-(--glinr-content-max) min-w-0 flex-col gap-(--glinr-page-gap)">
      <PageBanner
        size="compact"
        titleKey="nas:title"
        descriptionKey="nas:description"
        action={
          <Button className={SQUARE} onClick={() => setDialog('add')}>
            {t('connectNas')}
          </Button>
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
              className={SQUARE}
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
            className="glinr-surface flex flex-col gap-4 p-(--glinr-card-pad)"
          >
            <div className="flex flex-wrap items-start gap-x-6 gap-y-4">
              <NasChassis health={reading} large />
              <div className="flex min-w-0 flex-1 basis-64 flex-col gap-3">
                <div>
                  <h2 className="flex items-center gap-2 text-lg font-semibold">
                    <StatusShape state={LEVEL_STATE[level]} />
                    <span className="min-w-0 break-all">{selected}</span>
                    <span className="sr-only">{t(`level.${level}`)}</span>
                  </h2>
                  <p role="status" className="text-sm">
                    {summary}
                  </p>
                  {reading?.reachable ? (
                    <p className="text-xs text-muted-foreground tabular-nums">
                      {[
                        system?.model,
                        system?.version,
                        system?.temperature_c
                          ? `${String(system.temperature_c)} °C`
                          : null,
                        t('checkedAt', {
                          time: new Date(reading.checked_at).toLocaleTimeString(
                            i18n.language,
                          ),
                        }),
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    </p>
                  ) : null}
                </div>
                {reading?.reachable ? (
                  <VolumeGauges health={reading} detail />
                ) : null}
                <HostShares shares={hostShares} />
              </div>
              <div className="flex flex-wrap items-center gap-2">
                {current ? (
                  <Button
                    size="sm"
                    variant="outline"
                    className={SQUARE}
                    loading={health.isFetching}
                    onClick={() => void health.refetch()}
                  >
                    {t('refresh')}
                  </Button>
                ) : null}
                <a
                  href={dsmUrl(selected)}
                  target="_blank"
                  rel="noreferrer noopener"
                  className={cn(
                    buttonVariants({ variant: 'outline', size: 'sm' }),
                    SQUARE,
                  )}
                >
                  {t('openDsm')}
                  <ExternalLinkGlassIcon
                    aria-hidden="true"
                    className="size-4"
                  />
                </a>
                {current ? (
                  <DropdownMenu>
                    <DropdownMenuTrigger
                      aria-label={t('moreActions')}
                      render={
                        <Button
                          size="icon-sm"
                          variant="ghost"
                          className={SQUARE}
                        />
                      }
                    >
                      <EllipsisGlassIcon aria-hidden="true" />
                    </DropdownMenuTrigger>
                    <DropdownMenuContent>
                      <DropdownMenuItem onClick={() => setDialog('edit')}>
                        {t('edit')}
                      </DropdownMenuItem>
                      <DropdownMenuItem onClick={() => setRemoving(true)}>
                        {t('remove.action')}
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                ) : null}
              </div>
            </div>
            {loading || monitored.isError ? null : (
              <ProblemLines
                problems={nasProblems({
                  host: selected,
                  monitored: Boolean(current),
                  health: reading,
                  failed: health.isError,
                })}
                action={fixHere}
              />
            )}
          </section>
          {current ? <NasHistoryCard host={current.host} /> : null}
          <BackupMap
            title={t('backups.title')}
            lanes={lanes}
            coverage={coverage.data}
            failed={coverage.isError}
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
