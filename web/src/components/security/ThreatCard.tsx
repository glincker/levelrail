import { LoadError } from '@/components/LoadError'
import { isHiddenError } from '@/lib/attentionIncomplete'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useNodeThreats, useThreatAction } from '../../queries/threats'

interface Pending {
  container_id: string
  action: 'stop' | 'isolate'
  name: string
}

// Processes that look hijacked, with stop and network cut for their container. Hidden when clean.
export function ThreatCard({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation('threats')
  const { data, error, refetch } = useNodeThreats(nodeId)
  const act = useThreatAction(nodeId)
  const [pending, setPending] = useState<Pending | null>(null)
  if (error && !data && !isHiddenError(error)) {
    return (
      <section className="rounded-lg border border-border p-4">
        <LoadError
          title={t('title')}
          error={error}
          onRetry={() => void refetch()}
        />
      </section>
    )
  }
  if (!data?.threats.length) return null

  return (
    <section className="space-y-3 rounded-lg border border-border p-4">
      <h3 className="text-tone-danger text-sm font-medium">{t('title')}</h3>
      <ul className="space-y-3">
        {data.threats.map((x) => {
          const target = x.container_id
          const name = x.container || x.name
          return (
            <li key={x.pid} className="flex flex-wrap items-center gap-3">
              <div className="min-w-0 flex-1">
                <p className="text-sm break-words">
                  {t('process', {
                    name: x.name,
                    pid: x.pid,
                    cpu: Math.round(x.cpu_percent),
                  })}
                </p>
                <p className="text-xs break-all text-muted-foreground">
                  {[
                    ...x.reasons.map((r) => t(`reason.${r}`)),
                    x.container,
                    x.path,
                  ]
                    .filter(Boolean)
                    .join(', ')}
                </p>
              </div>
              {target ? (
                <>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() =>
                      setPending({
                        container_id: target,
                        action: 'isolate',
                        name,
                      })
                    }
                  >
                    {t('isolate')}
                  </Button>
                  <Button
                    size="sm"
                    variant="destructive"
                    onClick={() =>
                      setPending({ container_id: target, action: 'stop', name })
                    }
                  >
                    {t('stop')}
                  </Button>
                </>
              ) : null}
            </li>
          )
        })}
      </ul>
      <ConfirmDialog
        open={pending !== null}
        onOpenChange={(open) => (open ? undefined : setPending(null))}
        title={t(pending?.action === 'stop' ? 'stop' : 'isolate')}
        description={t('confirm', { name: pending?.name })}
        confirmLabel={t(pending?.action === 'stop' ? 'stop' : 'isolate')}
        onConfirm={() => {
          if (!pending) return
          act.mutate(pending, {
            onError: (err: Error) =>
              toast.add({
                title: t('failed'),
                description: err.message,
                type: 'error',
              }),
          })
          setPending(null)
        }}
      />
    </section>
  )
}

// ref: e70c093cfa3d
