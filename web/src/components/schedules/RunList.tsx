import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Link, useRouter } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ActionError } from '@/components/status/actions/shared'
import { Button } from '@/components/ui/button'
import { useRunScheduleNow, type ScheduleEntry } from '@/queries/schedules'
import { clockLabel, editRoute, targetRoute, type DayRun } from './runs'
import { KIND_ICON } from './kinds'

function Targets({ entry }: { entry: ScheduleEntry }) {
  // Without a router (isolated renders) names stay plain text.
  const router = useRouter({ warn: false }) as object | null
  const to = targetRoute(entry.resource_type)
  if (!router || !to || entry.targets.length === 0) {
    return (
      <TruncatedText
        as="span"
        text={entry.targets.join(', ')}
        className="min-w-0"
      />
    )
  }
  return (
    <span className="flex min-w-0 gap-2">
      {entry.targets.map((name) => (
        <TruncatedText
          key={name}
          as={Link}
          text={name}
          className="min-w-0 underline underline-offset-2"
          tagProps={{ to, params: { name } }}
        />
      ))}
    </span>
  )
}

function EditLink({ entry }: { entry: ScheduleEntry }) {
  const { t } = useTranslation('schedules')
  const router = useRouter({ warn: false }) as object | null
  const to = editRoute(entry)
  const name = entry.targets[0]
  if (!router || !to || !name) return null
  return (
    <Link
      to={to}
      params={{ name }}
      aria-label={t('editLabel', {
        kind: t(`kinds.${entry.kind}`),
        target: name,
      })}
      className="shrink-0 rounded-sm underline underline-offset-2 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
    >
      {t('edit')}
    </Link>
  )
}

function RunNow({ entry, path }: { entry: ScheduleEntry; path: string }) {
  const { t } = useTranslation('schedules')
  const router = useRouter({ warn: false }) as object | null
  const run = useRunScheduleNow(path)
  const to = editRoute(entry)
  const name = entry.targets[0] ?? ''
  const labels = {
    kind: t(`kinds.${entry.kind}`),
    target: [name, entry.label].filter(Boolean).join(' '),
  }
  if (run.isSuccess && router && to && name) {
    return (
      <Link
        to={to}
        params={{ name }}
        aria-label={t('resultLabel', labels)}
        className="shrink-0 rounded-sm underline underline-offset-2 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
      >
        {t('viewResult')}
      </Link>
    )
  }
  return (
    <>
      <Button
        size="sm"
        variant="outline"
        disabled={run.isPending || run.isSuccess}
        aria-label={t('runNowLabel', labels)}
        onClick={() => {
          run.mutate()
        }}
      >
        {t(run.isSuccess ? 'runStarted' : 'runNow')}
      </Button>
      <ActionError error={run.error} />
    </>
  )
}

export function RunList({ runs }: { runs: DayRun[] }) {
  const { t } = useTranslation('schedules')
  const name = (e: ScheduleEntry) =>
    [t(`kinds.${e.kind}`), e.targets.join(', ')].filter(Boolean).join(' ')

  return (
    <ul className="divide-y rounded-lg border">
      {runs.map(({ run, from }) => {
        const e = run.entry
        const Icon = KIND_ICON[e.kind]
        return (
          <li key={run.id} className="px-3 py-2 text-sm">
            <div className="flex items-center gap-2 sm:gap-3">
              <time dateTime={e.at} className="w-12 shrink-0 tabular-nums">
                {clockLabel(from)}
              </time>
              <Icon className="size-4 shrink-0" aria-hidden="true" />
              <span className="shrink-0 font-medium">
                {t(`kinds.${e.kind}`)}
              </span>
              <Targets entry={e} />
              {e.timezone ? (
                <span className="shrink-0 text-xs text-muted-foreground">
                  {t('cronZone', { zone: e.timezone })}
                </span>
              ) : null}
              <TruncatedText
                as="span"
                text={e.label ?? ''}
                className="ml-auto text-muted-foreground"
              />
              {e.run_path ? <RunNow entry={e} path={e.run_path} /> : null}
              <EditLink entry={e} />
            </div>
            {run.clashes.length > 0 ? (
              <p className="flex items-start gap-1.5 pt-1 text-xs text-warning">
                <TriangleAlertGlassIcon
                  className="size-4 shrink-0"
                  aria-hidden="true"
                />
                {t('clashesWith', {
                  others: [...new Set(run.clashes.map(name))].join('; '),
                })}
              </p>
            ) : null}
          </li>
        )
      })}
    </ul>
  )
}

// ref: 2b1554aab267
