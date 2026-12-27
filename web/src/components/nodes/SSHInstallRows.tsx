import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ApiError } from '../../lib/apiError'
import { nodeListQueryOptions } from '../../queries/nodes'
import {
  useSSHNodeProvisions,
  visibleSSHInstalls,
} from '../../queries/nodeSSHProvision'

const AddNodeWizard = lazy(() =>
  import('../AddNodeWizard').then((m) => ({ default: m.AddNodeWizard })),
)

const DISMISSED_KEY = 'ssh-installs-dismissed'

function readDismissed(): string[] {
  try {
    const value: unknown = JSON.parse(
      window.localStorage.getItem(DISMISSED_KEY) ?? '[]',
    )
    return Array.isArray(value)
      ? value.filter((id): id is string => typeof id === 'string')
      : []
  } catch {
    return []
  }
}

// Running and failed SSH installs, which have no node to show in the list yet.
export function SSHInstallRows() {
  const { t } = useTranslation('serverInstalls')
  const installs = useSSHNodeProvisions()
  const nodes = useQuery({ ...nodeListQueryOptions(), retry: false })
  const [retryName, setRetryName] = useState<string | null>(null)
  const [dismissed, setDismissed] = useState(readDismissed)
  const [openLogs, setOpenLogs] = useState<string[]>([])
  // Filtered after the newest-per-name step, so an older failure stays hidden.
  const rows = visibleSSHInstalls(
    installs.data ?? [],
    new Set((nodes.data ?? []).map((n) => n.name)),
  ).filter((row) => row.status !== 'failed' || !dismissed.includes(row.id))

  function dismiss(id: string) {
    const next = [...dismissed, id]
    setDismissed(next)
    try {
      window.localStorage.setItem(DISMISSED_KEY, JSON.stringify(next))
    } catch {
      // Storage is blocked: the row stays hidden until reload.
    }
  }
  function toggleLog(id: string) {
    setOpenLogs((ids) =>
      ids.includes(id) ? ids.filter((x) => x !== id) : [...ids, id],
    )
  }
  // Without the right to read installs there is nothing to act on here.
  const loadError =
    installs.isError &&
    !installs.data &&
    !(
      installs.error instanceof ApiError &&
      [401, 403, 404, 501].includes(installs.error.status)
    )
      ? installs.error.message
      : null

  return (
    <>
      {loadError ? (
        <Alert variant="destructive">
          <AlertDescription>
            {t('loadError', { message: loadError })}
          </AlertDescription>
        </Alert>
      ) : null}
      {rows.length > 0 ? (
        <Card>
          <CardHeader>
            <CardTitle>{t('cardTitle', { count: rows.length })}</CardTitle>
            <CardDescription>{t('cardDescription')}</CardDescription>
          </CardHeader>
          <CardContent>
            <ul className="divide-y divide-border">
              {rows.map((row) => (
                <li
                  key={row.id}
                  className="space-y-1.5 py-2 first:pt-0 last:pb-0"
                >
                  <span className="flex flex-wrap items-center gap-2 text-sm">
                    <span className="font-medium">{row.name}</span>
                    <Badge
                      variant={row.status === 'failed' ? 'destructive' : 'info'}
                    >
                      {t(`status.${row.status}`)}
                    </Badge>
                  </span>
                  {row.failure_reason && row.status === 'failed' ? (
                    <p className="text-xs break-words text-muted-foreground">
                      {t('reason', { reason: row.failure_reason })}
                    </p>
                  ) : null}
                  {row.log && row.status !== 'failed' ? (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      aria-expanded={openLogs.includes(row.id)}
                      onClick={() => toggleLog(row.id)}
                    >
                      {t('log')}
                    </Button>
                  ) : null}
                  {row.log &&
                  (row.status === 'failed' || openLogs.includes(row.id)) ? (
                    <div className="text-xs text-muted-foreground">
                      {row.status === 'failed' ? <p>{t('log')}</p> : null}
                      <pre className="mt-1 max-h-48 overflow-auto rounded-md bg-muted p-2 whitespace-pre-wrap">
                        {row.log}
                      </pre>
                    </div>
                  ) : null}
                  {row.status === 'failed' ? (
                    <span className="flex flex-wrap gap-2">
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        writeAction
                        onClick={() => setRetryName(row.name)}
                      >
                        {t('tryAgain')}
                      </Button>
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={() => dismiss(row.id)}
                      >
                        {t('dismiss')}
                      </Button>
                    </span>
                  ) : null}
                </li>
              ))}
            </ul>
          </CardContent>
        </Card>
      ) : null}
      {retryName === null ? null : (
        <Suspense fallback={null}>
          <AddNodeWizard
            preselect="ssh"
            sshName={retryName}
            open
            onOpenChange={(open) => {
              if (!open) setRetryName(null)
            }}
          />
        </Suspense>
      )}
    </>
  )
}

// ref: 20eedebf8490
