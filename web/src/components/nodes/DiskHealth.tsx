import { LoadError } from '@/components/LoadError'
import { isHiddenError } from '@/lib/attentionIncomplete'
import { useTranslation } from 'react-i18next'
import { useOnScreen } from '../../hooks/useOnScreen'
import { Sparkline } from '@/components/kit/Sparkline'
import { Button } from '@/components/ui/button'
import { useDiskHealth, useStartSelfTest } from '../../queries/diskHealth'

const COUNTERS = [
  'reallocated',
  'pending',
  'media_errors',
  'percent_used',
] as const

// Stored SMART history per disk; hidden until a reading exists.
export function DiskHealth({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation('diskHealth')
  const [ref, onScreen] = useOnScreen()
  const { data, error, refetch } = useDiskHealth(nodeId, onScreen)
  const test = useStartSelfTest(nodeId)
  if (error && !data && !isHiddenError(error)) {
    return (
      <section ref={ref} className="rounded-lg border border-border p-4">
        <LoadError
          title={t('title')}
          error={error}
          onRetry={() => void refetch()}
        />
      </section>
    )
  }
  if (!data || data.disks.length === 0) return null

  return (
    <section ref={ref} className="rounded-lg border border-border p-4">
      <h3 className="text-sm font-medium">{t('title')}</h3>
      <ul className="mt-3 divide-y divide-border">
        {data.disks.map((d) => (
          <li key={d.disk} className="space-y-2 py-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="font-mono text-sm">{d.disk}</p>
              {data.can_test ? (
                <div className="flex gap-2">
                  {(['short', 'long'] as const).map((kind) => (
                    <Button
                      key={kind}
                      size="sm"
                      variant="outline"
                      disabled={test.isPending}
                      onClick={() => test.mutate({ disk: d.disk, kind })}
                    >
                      {t(`test.${kind}`)}
                    </Button>
                  ))}
                </div>
              ) : null}
            </div>
            <dl className="grid gap-3 sm:grid-cols-4">
              {COUNTERS.map((c) => {
                const values = d.readings.flatMap((r) => r[c] ?? [])
                if (values.length === 0) return null
                const rising = d.rising.includes(c)
                return (
                  <div key={c} className="space-y-1">
                    <dt className="text-xs text-muted-foreground">
                      {t(`counter.${c}`)}
                    </dt>
                    <dd
                      className={
                        rising ? 'text-tone-danger text-lg' : 'text-lg'
                      }
                    >
                      {values.at(-1)}
                    </dd>
                    <Sparkline
                      values={values}
                      width="fill"
                      tone={rising ? 'danger' : 'neutral'}
                      ariaLabel={t(`counter.${c}`)}
                    />
                  </div>
                )
              })}
            </dl>
            {d.self_test ? (
              <p className="text-xs text-muted-foreground">{d.self_test}</p>
            ) : null}
          </li>
        ))}
      </ul>
      {test.isError ? (
        <p role="alert" className="text-tone-danger text-xs">
          {test.error.message}
        </p>
      ) : null}
    </section>
  )
}

// ref: 0af308e4e349
