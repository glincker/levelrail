import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BanGlassIcon, RefreshCwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { toast } from '@/components/ui/toast'
import { InfoTip, RelativeTime, StatusPill, type Tone } from '@/components/kit'
import { useUntypedNamespaceT, type UntypedT } from '@/i18n/untypedNamespaceT'
import {
  useModelKeys,
  useRevokeModelKey,
  useRotateModelKey,
} from '../queries/modelKeys'
import type { ModelKey } from '../types/models'
import { CreateModelKeyDialog } from './CreateModelKeyDialog'
import { ModelKeyConfirmDialog, type KeyAction } from './ModelKeyConfirmDialog'
import { ModelKeyRevealDialog } from './ModelKeyRevealDialog'
import { TruncatedText } from '@/components/ui/TruncatedText'

const STATUS_TONE: Record<ModelKey['status'], Tone> = {
  active: 'success',
  rotating: 'warning',
  expired: 'neutral',
  revoked: 'neutral',
}

function limitLabel(k: ModelKey, t: UntypedT): string {
  const parts: string[] = []
  if (k.rpm > 0) parts.push(t('keys.perMin', { n: k.rpm }))
  if (k.tpm > 0) parts.push(t('keys.tokMin', { n: k.tpm }))
  if (k.tpd > 0) parts.push(t('keys.tokDay', { n: k.tpd }))
  if (k.max_parallel > 0) parts.push(t('keys.parallel', { n: k.max_parallel }))
  if (k.allow_paths.length > 0)
    parts.push(t('keys.paths', { count: k.allow_paths.length }))
  return parts.length > 0 ? parts.join(', ') : t('keys.noLimits')
}

function columns(t: UntypedT): ResponsiveColumn<ModelKey>[] {
  return [
    {
      id: 'name',
      header: t('keys.name'),
      primary: true,
      cell: (k) => (
        <div className="text-xs">
          <div className="font-medium">{k.name}</div>
          <code className="font-mono text-muted-foreground">
            {k.key_prefix}
          </code>
          {k.created_by ? (
            <div className="text-muted-foreground">
              {t('keys.by', { name: k.created_by })}
            </div>
          ) : null}
        </div>
      ),
    },
    {
      id: 'status',
      header: t('keys.status'),
      cell: (k) => (
        <StatusPill
          tone={STATUS_TONE[k.status]}
          label={t(`keys.state.${k.status}`)}
          size="sm"
        />
      ),
    },
    {
      id: 'models',
      header: t('keys.models'),
      priority: 2,
      cell: (k) => (
        <TruncatedText
          as="span"
          text={
            k.allow_models.length > 0
              ? k.allow_models.join(', ')
              : t('keys.all')
          }
          className="block truncate text-xs"
        />
      ),
    },
    {
      id: 'limits',
      header: t('keys.limits'),
      priority: 2,
      cell: (k) => <span className="text-xs">{limitLabel(k, t)}</span>,
    },
    {
      id: 'lastUsed',
      header: t('keys.lastUsed'),
      priority: 3,
      cell: (k) => (
        <span className="text-xs">
          {k.last_used_at ? (
            <RelativeTime at={k.last_used_at} />
          ) : (
            t('keys.never')
          )}
        </span>
      ),
    },
    {
      id: 'expires',
      header: t('keys.expires'),
      priority: 3,
      cell: (k) => (
        <span className="text-xs">
          {k.expires_at ? <RelativeTime at={k.expires_at} /> : t('keys.never')}
        </span>
      ),
    },
  ]
}

interface PendingAction {
  action: KeyAction
  key: ModelKey
}

export function ModelKeysPanel({
  modelName,
  baseUrl,
}: {
  modelName: string
  baseUrl?: string
}) {
  const { t: tc } = useTranslation('common')
  const t = useUntypedNamespaceT('models')
  const keys = useModelKeys(modelName)
  const revoke = useRevokeModelKey(modelName)
  const rotate = useRotateModelKey(modelName)
  const [revealed, setRevealed] = useState<string | null>(null)
  const [confirm, setConfirm] = useState<PendingAction | null>(null)

  function fail(title: string) {
    return (error: Error) => {
      toast.add({ title, description: error.message, type: 'error' })
      setConfirm(null)
    }
  }

  function confirmAction(graceSeconds?: number) {
    if (!confirm) return
    if (confirm.action === 'revoke') {
      revoke.mutate(confirm.key.id, {
        onSuccess: () => {
          setConfirm(null)
        },
        onError: fail(t('keys.revokeFailed')),
      })
      return
    }
    rotate.mutate(
      { id: confirm.key.id, graceSeconds },
      {
        onSuccess: (res) => {
          setConfirm(null)
          setRevealed(res.api_key)
        },
        onError: fail(t('keys.rotateFailed')),
      },
    )
  }

  return (
    <section aria-label={t('keys.title')} className="space-y-2">
      <div className="flex flex-wrap items-center justify-between">
        <h3 className="flex items-center gap-1 text-sm font-semibold">
          {t('keys.title')}
          <InfoTip label={t('keys.about')}>{t('keys.aboutText')}</InfoTip>
        </h3>
        <CreateModelKeyDialog modelName={modelName} onCreated={setRevealed} />
      </div>
      {keys.isPending ? (
        <Skeleton className="h-16 w-full" />
      ) : keys.error ? (
        <p className="text-sm text-destructive">{keys.error.message}</p>
      ) : (
        <ResponsiveTable
          rows={keys.data}
          columns={columns(t)}
          getRowId={(k) => k.id}
          ariaLabel={tc('tableLabels.modelKeys')}
          renderActions={(k) => {
            const inactive = k.status === 'revoked' || k.status === 'expired'
            return (
              <span className="flex items-center whitespace-nowrap">
                {inactive || k.status === 'rotating' ? null : (
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t('keys.rotateOf', { name: k.name })}
                    title={t('keys.rotateTitle')}
                    onClick={() => {
                      setConfirm({ action: 'rotate', key: k })
                    }}
                  >
                    <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
                  </Button>
                )}
                {k.status === 'revoked' ? null : (
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t('keys.revokeOf', { name: k.name })}
                    title={t('keys.revokeNow')}
                    onClick={() => {
                      setConfirm({ action: 'revoke', key: k })
                    }}
                  >
                    <BanGlassIcon size="1.4em" aria-hidden="true" />
                  </Button>
                )}
              </span>
            )
          }}
        />
      )}
      {confirm ? (
        <ModelKeyConfirmDialog
          action={confirm.action}
          target={confirm.key}
          pending={revoke.isPending || rotate.isPending}
          onConfirm={confirmAction}
          onClose={() => {
            setConfirm(null)
          }}
        />
      ) : null}
      {revealed ? (
        <ModelKeyRevealDialog
          modelName={modelName}
          apiKey={revealed}
          baseUrl={baseUrl}
          onClose={() => {
            setRevealed(null)
          }}
        />
      ) : null}
    </section>
  )
}
