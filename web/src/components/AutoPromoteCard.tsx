import { ApiError } from '@/lib/apiError'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { Progress } from '@/components/ui/progress'
import { Switch } from '@/components/ui/switch'
import { formatDateTime } from '@/lib/formatDate'
import { useAutoPromote, useSetAutoPromote } from '../queries/promote'

const REFUSAL_CODES = new Set([
  'promote_no_next_environment',
  'promote_no_target_app',
  'promote_multiple_targets',
  'auto_promote_target_wrong_environment',
  'auto_promote_production_source',
  'auto_promote_credential',
])

// AutoPromoteCard is "apps auto-promote" on the dashboard: the switch, the
// current release's soak and what happened last time.
export function AutoPromoteCard({
  appName,
  target,
  open,
}: {
  appName: string
  target: string
  open: boolean
}) {
  const tx = useUntypedNamespaceT('envDialogs')
  const state = useAutoPromote(appName, open)
  const set = useSetAutoPromote(appName)
  const data = state.data
  const error = set.error ?? state.error
  const soak = data?.enabled ? data.soak : undefined
  const minutes = Math.ceil((data?.required_seconds ?? 0) / 60)
  const percent = soak
    ? soak.required_seconds > 0
      ? Math.min(
          100,
          Math.round((soak.healthy_seconds / soak.required_seconds) * 100),
        )
      : soak.healthy
        ? 100
        : 0
    : 0
  const last = data?.last
  const errorText =
    error instanceof ApiError && error.code && REFUSAL_CODES.has(error.code)
      ? tx(`autoPromote.refusal.${error.code}`, {
          environment: error.environment ?? '',
        })
      : error?.message

  return (
    <section className="space-y-2 rounded-lg border p-3">
      <label className="flex items-center justify-between gap-3 text-sm font-medium">
        {tx('autoPromote.title')}
        <Switch
          checked={data?.enabled ?? false}
          disabled={!data || set.isPending}
          onCheckedChange={(enabled) => {
            set.mutate({ enabled, target })
          }}
        />
      </label>
      <p className="text-xs text-muted-foreground">
        {tx('autoPromote.hint', { minutes })}
      </p>
      {data?.enabled && data.target_app ? (
        <p className="text-xs">
          {tx(
            data.needs_approval
              ? 'autoPromote.targetApproval'
              : 'autoPromote.targetDirect',
            { target: data.target_app },
          )}
        </p>
      ) : null}
      {soak ? (
        <Progress value={percent} aria-label={tx('autoPromote.soak')} />
      ) : null}
      {data?.waiting ? (
        <p className="text-xs text-muted-foreground">
          {tx(`autoPromote.waiting.${data.waiting}`, { percent })}
          {data.waiting === 'blocked' && data.detail
            ? ` ${data.detail}`
            : null}
        </p>
      ) : null}
      {last ? (
        <p className="text-xs text-muted-foreground">
          {tx('autoPromote.last', {
            time: formatDateTime(last.at),
            target: last.target_app,
            result: tx(
              `autoPromote.result.${
                last.result === 'approval_pending' &&
                last.approval_status &&
                last.approval_status !== 'pending'
                  ? 'approval_decided'
                  : last.result
              }`,
              { status: last.approval_status },
            ),
          })}
          {last.detail ? ` ${last.detail}` : null}
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="text-xs text-destructive">
          {errorText}
        </p>
      ) : null}
    </section>
  )
}

// ref: 7337ea69b474
