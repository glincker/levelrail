import { Link } from '@tanstack/react-router'
import { SunGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { GlassTile } from '@/components/ui/glass-tile'
import { getActiveLocale } from '../../lib/activeLocale'
import { isHiddenLoadError } from '../../lib/apiError'
import { LoadError } from '../LoadError'
import {
  useWakeAhead,
  type WakeAheadProof,
  type WakeAheadWindow,
} from '../../queries/wakeAhead'

// Times follow the report's zone, the clock the pattern repeats on.
function formatIn(
  iso: string,
  timeZone: string,
  options: Intl.DateTimeFormatOptions,
): string {
  const date = new Date(iso)
  try {
    return new Intl.DateTimeFormat(getActiveLocale(), {
      ...options,
      timeZone,
    }).format(date)
  } catch {
    return new Intl.DateTimeFormat(undefined, options).format(date)
  }
}

function WindowRow({
  window: w,
  timeZone,
}: Readonly<{ window: WakeAheadWindow; timeZone: string }>) {
  const { t } = useTranslation('wakeAhead')
  const time = (iso: string) => formatIn(iso, timeZone, { timeStyle: 'short' })
  const weekly = w.repeat === 'weekly'
  return (
    <li className="py-2">
      <p className="text-sm text-foreground">
        {t(weekly ? 'weekly' : 'daily', {
          day: formatIn(w.start, timeZone, { weekday: 'long' }),
          start: time(w.start),
          end: time(w.end),
          wake: time(w.wake_at),
        })}
      </p>
      <p className="text-xs text-muted-foreground">
        {t(weekly ? 'weeks' : 'days', { hits: w.hits, periods: w.periods })}
      </p>
    </li>
  )
}

function ProofRow({
  scope,
  proof,
}: Readonly<{ scope: 'proofApp' | 'proofFleet'; proof: WakeAheadProof }>) {
  const { t } = useTranslation('wakeAhead')
  const saved = proof.wait_saved_ms
  return (
    <li className="py-2">
      <p className="text-sm text-foreground">{t(scope)}</p>
      {proof.hits + proof.misses === 0 ? (
        <p className="text-xs text-muted-foreground">{t('proofNoData')}</p>
      ) : (
        <>
          <p className="text-xs text-muted-foreground">
            {t('proofCounts', {
              hits: proof.hits,
              misses: proof.misses,
              avoided: proof.cold_starts_avoided,
            })}
          </p>
          <p className="text-xs text-muted-foreground">
            {saved === undefined
              ? t('savedNoData')
              : t('saved', {
                  time: new Intl.NumberFormat(getActiveLocale(), {
                    style: 'unit',
                    unit: 'second',
                    maximumFractionDigits: 1,
                  }).format(saved / 1000),
                  measured: proof.measured_hits,
                })}
          </p>
        </>
      )}
    </li>
  )
}

/** WakeAheadCard reports when visits repeat. and what early wakes achieved. */
export function WakeAheadCard({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('wakeAhead')
  const { data, error, refetch } = useWakeAhead(appName)

  if (isHiddenLoadError(error) || (!data && !error)) return null

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <GlassTile size="sm" tone="muted">
            <SunGlassIcon />
          </GlassTile>
          {t('title')}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-2">
        {!data ? (
          <LoadError
            title={t('loadError')}
            error={error}
            onRetry={() => void refetch()}
          />
        ) : data.status === 'pattern' ? (
          <>
            <p className="text-sm font-medium text-foreground">
              {t('pattern')}
            </p>
            <ul className="divide-y divide-border">
              {data.windows.map((w) => (
                <WindowRow
                  key={`${w.repeat}-${w.start}`}
                  window={w}
                  timeZone={data.timezone}
                />
              ))}
            </ul>
            <p className="text-xs text-muted-foreground">
              {t('zone', { zone: data.timezone })}
            </p>
          </>
        ) : (
          <p className="text-sm font-medium text-foreground">
            {data.status === 'not_enough_history'
              ? t('notEnough', {
                  recorded: data.recorded_days,
                  needed: data.needed_days,
                })
              : t('noPattern')}
          </p>
        )}
        {data?.proof && data.fleet_proof && (
          <ul className="divide-y divide-border">
            <ProofRow scope="proofApp" proof={data.proof} />
            <ProofRow scope="proofFleet" proof={data.fleet_proof} />
          </ul>
        )}
        <p className="text-xs text-muted-foreground">
          {t('readOnly')}{' '}
          <Link
            to="/settings/security-runtime"
            search={{ q: 'wake_ahead.enabled' }}
            className="text-foreground underline underline-offset-2"
          >
            {t('openSetting')}
          </Link>
        </p>
      </CardContent>
    </Card>
  )
}

// ref: 6cee07ebe90e
