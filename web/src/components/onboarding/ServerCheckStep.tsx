import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleMinusGlassIcon,
  CpuGlassIcon,
  DatabaseGlassIcon,
  GlobeGlassIcon,
  LayersGlassIcon,
  MemoryStickGlassIcon,
  NetworkGlassIcon,
  RefreshCwGlassIcon,
  ServerGlassIcon,
  ShieldCheckGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { cn } from '@/lib/utils'
import { BrandIcon } from '../BrandIcon'
import { DoctorCheckRow } from '../DoctorCheckRow'
import { groupChecks } from '../../lib/doctorModel'
import {
  runDoctorCheck,
  systemDoctorQueryOptions,
  type DoctorCheck,
} from '../../queries/systemDoctor'
import { rise } from './rise'
import { checkId, splitChecks } from './serverChecks'
import { ServerFacts } from './ServerFacts'

const SHOWN_PROBLEMS = 2
const MARKS = 6

/** Problems a later step fixes. Only named here: a jump there would leave out the address and the app. */
const LATER_STEP: Partial<Record<string, 'backups' | 'address'>> = {
  control_plane_backup: 'backups',
  control_plane_dr: 'backups',
  dns_domains: 'address',
}

const ICONS: Record<string, UiIcon> = {
  ram: MemoryStickGlassIcon,
  cpu: CpuGlassIcon,
  disk_space: DatabaseGlassIcon,
  database: DatabaseGlassIcon,
  data_dir_writable: DatabaseGlassIcon,
  firewall: ShieldCheckGlassIcon,
  dns_domains: GlobeGlassIcon,
  reachability: GlobeGlassIcon,
}
const GROUP_ICONS: Record<string, UiIcon> = {
  runtime: LayersGlassIcon,
  network: NetworkGlassIcon,
  security: ShieldCheckGlassIcon,
  backups: DatabaseGlassIcon,
}

function CheckMark({ check }: { check: DoctorCheck }) {
  const id = checkId(check)
  if (id.startsWith('docker') || id === 'container_runtime')
    return <BrandIcon name="docker" className="size-6" />
  const Icon = ICONS[id] ?? GROUP_ICONS[check.group ?? ''] ?? ServerGlassIcon
  return <Icon aria-hidden="true" className="size-6 text-brand" />
}

/** One quiet row: what was looked at and what was measured. */
function CheckLine({ check, index }: { check: DoctorCheck; index: number }) {
  const { t } = useTranslation('onboarding')
  const passed = check.status === 'ok'
  const StatusIcon = passed ? CircleCheckGlassIcon : CircleMinusGlassIcon
  return (
    <li
      className={cn(
        'flex min-w-0 items-center gap-3 rounded-xl bg-foreground/4 px-3 py-2',
        rise(index),
      )}
    >
      <span className="shrink-0">
        <CheckMark check={check} />
      </span>
      <span className="min-w-0 flex-1">
        <span className="block text-sm font-medium wrap-anywhere">
          {check.name}
        </span>
        <TruncatedText
          as="span"
          text={[check.message, check.evidence].filter(Boolean).join(' · ')}
          className="block text-sm text-muted-foreground"
        />
      </span>
      <StatusIcon
        role="img"
        aria-label={t(passed ? 'server.pass' : 'server.notChecked')}
        className={cn(
          'size-5 shrink-0',
          passed ? 'text-tone-success' : 'text-muted-foreground',
        )}
      />
    </li>
  )
}

function CheckGrid({ checks }: { checks: readonly DoctorCheck[] }) {
  return (
    <ul className="grid gap-2 sm:grid-cols-2">
      {checks.map((check, i) => (
        <CheckLine
          key={`${check.code}-${check.name}`}
          check={check}
          index={i}
        />
      ))}
    </ul>
  )
}

function Report({
  checks,
  busy,
  onRefresh,
}: {
  checks: readonly DoctorCheck[]
  busy: boolean
  onRefresh: () => Promise<unknown>
}) {
  const { t } = useTranslation('onboarding')
  const { t: ts } = useTranslation('settings')
  const [all, setAll] = useState(false)
  const [showRest, setShowRest] = useState(false)
  const { problems, rest } = splitChecks(checks)
  const passed = checks.filter((c) => c.status === 'ok').length
  const clean = problems.length === 0
  // Nothing left that stands in the way of a first app.
  const ready = problems.every(
    (c) => c.status === 'warn' && LATER_STEP[checkId(c)],
  )
  const hasMore = problems.length > SHOWN_PROBLEMS
  const SummaryIcon = ready ? CircleCheckGlassIcon : CircleAlertGlassIcon

  return (
    <>
      <div
        className={cn(
          'flex flex-wrap items-center gap-3 rounded-2xl px-4 py-3',
          ready ? 'bg-tone-success-soft' : 'bg-tone-warning-soft',
        )}
      >
        <SummaryIcon
          aria-hidden="true"
          className={cn(
            'size-8 shrink-0',
            ready ? 'text-tone-success' : 'text-tone-warning',
          )}
        />
        <div role="status" className="min-w-0 flex-1">
          <p className="text-base font-semibold">
            {!clean
              ? ready
                ? t('server.ready')
                : t('server.toReview', { n: problems.length })
              : // A check that could not run is no pass.
                t(
                  passed === checks.length
                    ? 'server.allGood'
                    : 'server.noProblems',
                )}
          </p>
          <p className="text-sm text-muted-foreground tabular-nums">
            {t('server.passed', { passed, total: checks.length })}
          </p>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={busy}
          onClick={() => void onRefresh()}
        >
          <RefreshCwGlassIcon aria-hidden="true" />
          {t('server.recheck')}
        </Button>
      </div>
      {problems.length > 0 ? (
        <ul className="space-y-2">
          {(all ? problems : problems.slice(0, SHOWN_PROBLEMS)).map(
            (check, i) => {
              const later = LATER_STEP[checkId(check)]
              return (
                <li
                  key={`${check.code}-${check.name}`}
                  className={cn(
                    'flex flex-wrap items-center rounded-xl bg-foreground/4',
                    rise(i),
                  )}
                >
                  <div className="min-w-0 flex-1 basis-80">
                    <DoctorCheckRow
                      check={check}
                      onRecheck={
                        check.check_id
                          ? async () => {
                              await runDoctorCheck(check.check_id ?? '')
                              await onRefresh()
                            }
                          : undefined
                      }
                    />
                  </div>
                  {later ? (
                    <p className="px-4 py-2.5 text-sm text-muted-foreground">
                      {t('server.later', { step: t(`steps.${later}.label`) })}
                    </p>
                  ) : null}
                </li>
              )
            },
          )}
        </ul>
      ) : null}
      {hasMore ? (
        <Button
          type="button"
          variant="outline"
          size="sm"
          aria-expanded={all}
          onClick={() => setAll(!all)}
        >
          {all
            ? t('server.showLess')
            : t('server.showProblems', { n: problems.length })}
        </Button>
      ) : null}
      <ServerFacts />
      {rest.length > 0 ? (
        <div className="rounded-xl bg-foreground/4">
          <div className="flex flex-wrap items-center gap-3 px-3 py-2.5 text-sm font-medium">
            <span className="min-w-0 flex-1">
              {t('server.healthy', { n: rest.length })}
            </span>
            <span aria-hidden="true" className="flex shrink-0 gap-1.5">
              {rest.slice(0, MARKS).map((check) => (
                <CheckMark key={`${check.code}-${check.name}`} check={check} />
              ))}
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              aria-expanded={showRest}
              onClick={() => setShowRest(!showRest)}
            >
              {showRest ? t('server.showLess') : t('server.showChecks')}
            </Button>
          </div>
          {showRest ? (
            <div className="space-y-3 px-3 pb-3">
              {groupChecks(rest).map((group) => (
                <section key={group.id} className="space-y-2">
                  <h3 className="text-sm font-medium text-muted-foreground">
                    {ts(`doctorPage.groups.${group.id}.title`)}
                  </h3>
                  <CheckGrid checks={group.checks} />
                </section>
              ))}
            </div>
          ) : null}
        </div>
      ) : null}
    </>
  )
}

/** ServerCheckStep shows what the doctor measured, with a timeout and retry instead of an endless spinner. */
export default function ServerCheckStep() {
  const { t } = useTranslation('onboarding')
  const doctor = useQuery({ ...systemDoctorQueryOptions(), retry: false })
  if (doctor.isPending) {
    return (
      <div className="space-y-4">
        <p role="status" className="text-base text-muted-foreground">
          {t('server.checking')}
        </p>
        <ServerFacts />
        <div aria-hidden="true" className="grid gap-2 sm:grid-cols-2">
          {Array.from({ length: 2 }, (_, i) => (
            <Skeleton key={i} className="h-14 w-full rounded-xl" />
          ))}
        </div>
      </div>
    )
  }
  const checks = doctor.data?.checks ?? []
  if (doctor.isError || checks.length === 0) {
    return (
      <div className="space-y-4">
        <div
          role="alert"
          className="flex flex-wrap items-center justify-between gap-3 rounded-2xl bg-tone-warning-soft px-4 py-3"
        >
          <p className="text-base">
            {t(doctor.isError ? 'server.failed' : 'server.empty')}
          </p>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={doctor.isFetching}
            onClick={() => void doctor.refetch()}
          >
            {t('server.recheck')}
          </Button>
        </div>
        <ServerFacts />
      </div>
    )
  }
  return (
    <div className="space-y-4">
      <Report
        checks={checks}
        busy={doctor.isFetching}
        onRefresh={() => doctor.refetch()}
      />
    </div>
  )
}

// ref: 9742fa762a55
