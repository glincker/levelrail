import { lazy, Suspense, useState, useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { useCanWriteSensitive } from '../../hooks/useCanWriteSensitive'
import { formatDate } from '../../lib/format'
import {
  activeRuns,
  PREVIOUS_SUFFIX,
  runKey,
  subscribeRuns,
} from '../../lib/replaceLeakedSecret'
import {
  useDismissSecretLeak,
  useSecretLeaks,
  type SecretLeak,
} from '../../queries/secretLeaks'

const ReplaceLeakedSecretDialog = lazy(
  () => import('./ReplaceLeakedSecretDialog'),
)

// Keyed here so every mount drops an open dialog and its typed value when the app changes.
export function SecretLeaksSection({ appName }: { appName: string }) {
  return <AppSecretLeaks key={appName} appName={appName} />
}

// Hidden while there is nothing to report, so a clean app gets no extra card.
function AppSecretLeaks({ appName }: { appName: string }) {
  const { t } = useTranslation('secretLeaks')
  const { data } = useSecretLeaks(appName)
  const dismiss = useDismissSecretLeak(appName)
  const canWrite = useCanWriteSensitive()
  const [replacing, setReplacing] = useState<SecretLeak | null>(null)
  const runs = useSyncExternalStore(subscribeRuns, activeRuns)
  const leaks = Array.isArray(data) ? data : []
  // The dialog outlives its finding, which leaves the list once it closes.
  if (leaks.length === 0 && !replacing) return null
  const card = (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent>
        <ul className="divide-y divide-border">
          {leaks.map((leak) => (
            <li
              key={leak.id}
              className="flex flex-wrap items-center justify-between gap-3 py-2"
            >
              <div className="min-w-0 space-y-0.5">
                <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
                  <span className="break-all font-mono">{leak.name}</span>
                  <Badge variant="muted">{t(`kind.${leak.kind}`)}</Badge>
                </p>
                <p className="text-xs text-muted-foreground">
                  {t('seen', {
                    count: leak.count,
                    when: formatDate(leak.last_seen, ''),
                  })}
                </p>
                <p className="text-xs text-muted-foreground">
                  {t(`fix.${leak.kind}`)}
                </p>
              </div>
              {canWrite ? (
                <div className="flex items-center gap-2">
                  {leak.kind === 'secret' &&
                  !leak.name.endsWith(PREVIOUS_SUFFIX) ? (
                    <Button
                      size="sm"
                      disabled={runs.has(runKey(leak.app, leak.id))}
                      onClick={() => {
                        setReplacing(leak)
                      }}
                    >
                      {t(
                        runs.has(runKey(leak.app, leak.id))
                          ? 'replace.inProgress'
                          : 'replace.open',
                      )}
                    </Button>
                  ) : null}
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={
                      dismiss.isPending || runs.has(runKey(leak.app, leak.id))
                    }
                    onClick={() => {
                      dismiss.mutate(leak.id)
                    }}
                  >
                    {t('dismiss')}
                  </Button>
                </div>
              ) : null}
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  )
  return (
    <>
      {leaks.length > 0 ? card : null}
      {replacing ? (
        <Suspense fallback={null}>
          <ReplaceLeakedSecretDialog
            leak={replacing}
            onClose={() => {
              setReplacing(null)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: 1fce1f4ed2e6
