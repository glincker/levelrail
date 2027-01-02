import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Button, buttonVariants } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { apiRequest } from '../../lib/apiRequest'
import { appKeys } from '../../queries/apps'
import {
  sleepCandidatesKey,
  type SleepCandidate,
} from '../../queries/sleepCandidates'
import { sleepFleetKey } from '../../queries/sleepFleet'
import { ENABLE_IDLE_MINUTES } from './sleepPresets'

const PAGE = 9
const IDLE_CHOICES = [
  Math.max(1, Math.round(ENABLE_IDLE_MINUTES / 2)),
  ENABLE_IDLE_MINUTES,
  ENABLE_IDLE_MINUTES * 2,
]

// internal/appsleep's warning codes.
const WARNING_CODES = new Set([
  'no_domain',
  'direct_traffic_only',
  'background_work_invisible',
  'trial_deployment',
  'multiple_replicas',
  'dependency_of_other_apps',
  'stateful_image',
  'last_wake_failed',
])

// A request cannot bring these back reliably, so "select all" leaves them out.
const OPT_IN_ONLY = ['no_domain', 'stateful_image', 'last_wake_failed']

function known(app: SleepCandidate): string[] {
  return (app.warning_codes ?? []).filter((c) => WARNING_CODES.has(c))
}

async function enableSleep(names: string[], minutes: number) {
  const failed: { name: string; message: string }[] = []
  // One at a time: each app is authorized and reconciled on its own route.
  for (const name of names) {
    try {
      await apiRequest<unknown>(
        `/api/v1/apps/${encodeURIComponent(name)}/sleep`,
        {
          method: 'PUT',
          body: { idle_minutes: minutes },
          fallbackMessage: 'sleep request failed',
        },
      )
    } catch (e) {
      failed.push({ name, message: e instanceof Error ? e.message : '' })
    }
  }
  return failed
}

/** CouldSleepList turns on sleep when idle for the apps the user ticks. */
export function CouldSleepList({
  apps,
  canAct,
}: Readonly<{ apps: SleepCandidate[]; canAct: boolean }>) {
  const { t } = useTranslation('sleepBulk')
  const client = useQueryClient()
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set())
  const [minutes, setMinutes] = useState(ENABLE_IDLE_MINUTES)
  const [confirming, setConfirming] = useState(false)
  const [showAll, setShowAll] = useState(false)

  // A warning every app carries is said once instead of on each row.
  const shared =
    apps.length > 1
      ? [...WARNING_CODES].filter((c) =>
          apps.every((a) => known(a).includes(c)),
        )
      : []
  const safe = apps.filter(
    (a) => !known(a).some((c) => OPT_IN_ONLY.includes(c)),
  )
  const selected = apps.filter((a) => picked.has(a.name)).map((a) => a.name)
  const allPicked = safe.length > 0 && safe.every((a) => picked.has(a.name))

  const apply = useMutation({
    mutationFn: (names: string[]) => enableSleep(names, minutes),
    onSuccess: (failed, names) => {
      setConfirming(false)
      setPicked(new Set(failed.map((f) => f.name)))
      const done = names.length - failed.length
      if (done > 0) {
        toast.add({
          title: t('candidates.enabled', { count: done }),
          type: 'success',
        })
      }
      for (const f of failed) {
        toast.add({
          title: t('candidates.failed', { name: f.name, message: f.message }),
          type: 'error',
        })
      }
      for (const queryKey of [sleepCandidatesKey, sleepFleetKey, appKeys.all]) {
        void client.invalidateQueries({ queryKey })
      }
    },
  })

  const toggle = (name: string, on: boolean) => {
    const next = new Set(picked)
    if (on) next.add(name)
    else next.delete(name)
    setPicked(next)
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <h4 className="text-sm font-medium">
          {t('candidates.could')}{' '}
          <span className="text-muted-foreground tabular-nums">
            {apps.length}
          </span>
        </h4>
        {canAct ? (
          <>
            <label className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={allPicked}
                indeterminate={!allPicked && selected.length > 0}
                onCheckedChange={(on) =>
                  setPicked(new Set(on ? safe.map((a) => a.name) : []))
                }
              />
              {t('candidates.selectAll')}
            </label>
            <div
              role="group"
              aria-label={t('candidates.idleAfter')}
              className="ml-auto flex items-center gap-1"
            >
              <span className="mr-1 text-xs text-muted-foreground">
                {t('candidates.idleAfter')}
              </span>
              {IDLE_CHOICES.map((m) => (
                <Button
                  key={m}
                  type="button"
                  size="xs"
                  variant={m === minutes ? 'secondary' : 'ghost'}
                  aria-pressed={m === minutes}
                  onClick={() => setMinutes(m)}
                >
                  {t('candidates.minutes', { count: m })}
                </Button>
              ))}
            </div>
            <Button
              type="button"
              size="sm"
              disabled={selected.length === 0 || apply.isPending}
              onClick={() => setConfirming(true)}
            >
              {apply.isPending
                ? t('working')
                : t('candidates.turnOn', { count: selected.length })}
            </Button>
          </>
        ) : null}
      </div>
      {shared.length > 0 ? (
        <p className="rounded-lg bg-tone-warning/10 px-3 py-2 text-xs text-tone-warning">
          <span className="font-medium">{t('candidates.sharedNote')} </span>
          {shared.map((c) => t(`candidates.warnings.${c}`)).join(' ')}
        </p>
      ) : null}
      <ul className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
        {(showAll ? apps : apps.slice(0, PAGE)).map((a) => (
          <li
            key={a.name}
            className="flex items-start gap-2.5 rounded-lg border border-border px-3 py-2.5 transition-colors hover:bg-muted/50 has-data-checked:border-(--glinr-accent-solid) motion-reduce:transition-none"
          >
            {canAct ? (
              <Checkbox
                className="mt-0.5"
                aria-label={t('candidates.select', { name: a.name })}
                checked={picked.has(a.name)}
                onCheckedChange={(on) => toggle(a.name, on)}
              />
            ) : null}
            <div className="min-w-0 flex-1">
              <p className="text-sm font-medium break-all">{a.name}</p>
              {known(a)
                .filter((c) => !shared.includes(c))
                .map((c) => (
                  <p key={c} className="text-xs text-tone-warning">
                    {t(`candidates.warnings.${c}`)}
                  </p>
                ))}
            </div>
            <Link
              to="/apps/$name/sleep"
              params={{ name: a.name }}
              aria-label={`${t('candidates.open')}: ${a.name}`}
              className={buttonVariants({ size: 'xs', variant: 'ghost' })}
            >
              {t('candidates.settings')}
            </Link>
          </li>
        ))}
      </ul>
      {apps.length > PAGE ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          aria-expanded={showAll}
          onClick={() => setShowAll(!showAll)}
        >
          {showAll
            ? t('candidates.showFewer')
            : t('candidates.showAll', { count: apps.length })}
        </Button>
      ) : null}
      {confirming ? (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open && !apply.isPending) setConfirming(false)
          }}
          title={t('candidates.turnOn', { count: selected.length })}
          description={t('candidates.turnOnBody', { minutes })}
          confirmLabel={t('candidates.turnOnConfirm')}
          pending={apply.isPending}
          onConfirm={() => apply.mutate(selected)}
        >
          <ul className="max-h-48 overflow-auto rounded-md bg-muted p-2 text-sm">
            {selected.map((n) => (
              <li key={n} className="break-all">
                {n}
              </li>
            ))}
          </ul>
        </ConfirmDialog>
      ) : null}
    </div>
  )
}

// ref: 5a7b61b0f22b
