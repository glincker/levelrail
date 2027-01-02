import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { MemoryStickGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { GlassTile } from '@/components/ui/glass-tile'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatDate, formatSize } from '@/lib/format'
import {
  useReclaimableMemory,
  type ReclaimLimitResult,
} from '../../queries/reclaimableMemory'
import { LoadError } from '../LoadError'
import {
  ReclaimLimitDialog,
  type ReclaimLimitTarget,
} from './ReclaimLimitDialog'

/** What idle apps on this server could give back. Limits change only on confirm. */
export function ReclaimableMemoryCard() {
  const { t } = useTranslation('reclaimableMemory')
  const report = useReclaimableMemory()
  const data = report.data
  const [target, setTarget] = useState<ReclaimLimitTarget | null>(null)
  const [result, setResult] = useState<ReclaimLimitResult | null>(null)
  const size = (bytes: number) => (bytes ? formatSize(bytes) : t('noLimit'))
  if (data === null || (data === undefined && !report.isError)) return null
  // Apps with a limit in place stay listed after they stop being candidates.
  const rows = data
    ? [
        ...data.candidates,
        ...data.skipped.flatMap((s) =>
          s.applied
            ? [
                {
                  app: s.app,
                  applied: s.applied,
                  memory_bytes: 0,
                  expected_bytes: 0,
                },
              ]
            : [],
        ),
      ]
    : []
  const skipped = data?.skipped.filter((s) => !s.applied) ?? []

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <GlassTile size="sm" tone="muted">
            <MemoryStickGlassIcon />
          </GlassTile>
          {t('title')}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {!data ? (
          <LoadError
            error={report.error}
            onRetry={() => void report.refetch()}
          />
        ) : (
          <>
            {data.blocked ? (
              <p>
                {t(`reason.${data.blocked}`, { defaultValue: data.blocked })}
              </p>
            ) : (
              <>
                <p className="text-lg font-semibold tabular-nums">
                  {t('total', { value: formatSize(data.expected_bytes) })}
                </p>
                <p className="text-muted-foreground">
                  {t('host', {
                    available: formatSize(data.host_available_bytes),
                    total: formatSize(data.host_total_bytes),
                  })}
                </p>
                {data.candidates.length === 0 ? (
                  <p className="text-muted-foreground">{t('none')}</p>
                ) : null}
              </>
            )}
            {rows.length > 0 ? (
              <ul
                aria-label={t('candidates')}
                className="divide-y divide-border"
              >
                {rows.map((c) => {
                  const mode = c.applied ? 'revert' : 'apply'
                  return (
                    <li
                      key={c.app}
                      className="flex flex-wrap justify-between gap-x-4 py-1.5"
                    >
                      <TruncatedText
                        as={Link}
                        text={c.app}
                        tagProps={{
                          to: '/apps/$name/sleep',
                          params: { name: c.app },
                        }}
                        className="flex-1 basis-32 text-primary hover:underline"
                      />
                      {c.memory_bytes ? (
                        <span className="text-muted-foreground tabular-nums">
                          {t('upTo', {
                            value: formatSize(c.expected_bytes),
                            used: formatSize(c.memory_bytes),
                          })}
                        </span>
                      ) : null}
                      {c.applied ? (
                        <span className="w-full text-muted-foreground tabular-nums">
                          {t('appliedLimit', {
                            to: size(c.applied.memory_bytes),
                            from: size(c.applied.previous_memory_bytes),
                            date: formatDate(c.applied.applied_at, ''),
                          })}
                        </span>
                      ) : null}
                      <span className="flex w-full justify-end">
                        <Button
                          type="button"
                          size="sm"
                          variant={mode === 'apply' ? 'outline' : 'ghost'}
                          className="max-sm:min-h-11"
                          writeAction
                          aria-label={t(`${mode}Title`, { app: c.app })}
                          onClick={() => {
                            setTarget({
                              app: c.app,
                              mode,
                              memoryBytes: c.memory_bytes,
                            })
                          }}
                        >
                          {t(mode)}
                        </Button>
                      </span>
                    </li>
                  )
                })}
              </ul>
            ) : null}
            {skipped.length > 0 ? (
              <details>
                <summary className="cursor-pointer text-muted-foreground">
                  {t('skipped', { count: skipped.length })}
                </summary>
                <ul className="mt-2 space-y-1">
                  {skipped.map((s) => (
                    <li key={s.app} className="break-words">
                      <span className="font-medium">{s.app}</span>{' '}
                      <span className="text-muted-foreground">
                        {t(`reason.${s.reason}`, { defaultValue: s.reason })}
                      </span>
                    </li>
                  ))}
                </ul>
              </details>
            ) : null}
          </>
        )}
        {result ? (
          <p role="status" className="break-words">
            {t('changed', {
              app: result.app,
              from: size(result.previous_memory_bytes),
              to: size(result.memory_bytes),
            })}
            {result.applied_live ? null : ` ${t('nextRestart')}`}
          </p>
        ) : null}
        <p className="text-xs text-muted-foreground">{t('description')}</p>
      </CardContent>
      {target ? (
        <ReclaimLimitDialog
          target={target}
          onClose={() => setTarget(null)}
          onDone={setResult}
        />
      ) : null}
    </Card>
  )
}

// ref: 8c44c2e0b73c
