import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckCheckGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { toast } from '@/components/ui/toast'
import { hubStepUpMessage, useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  useDriftAction,
  useDriftList,
  type DriftItem,
  type DriftPlan,
} from '../../../queries/cloudflareInventory'
import { ManagedByChip } from '../ManagedByChip'
import type { CloudflareTabProps } from '../tabRegistry'

interface Pending {
  item: DriftItem
  plan: DriftPlan
}

const show = (v: unknown) =>
  typeof v === 'string' ? v : (JSON.stringify(v) ?? '')

function Diff({ item }: Readonly<{ item: DriftItem }>) {
  const { t } = useTranslation('cloudflareHub')
  if (item.diff.length === 0) {
    return (
      <p className="px-3 pb-3 text-xs text-muted-foreground">
        {t('drift.noDiff')}
      </p>
    )
  }
  return (
    <dl className="grid gap-1 px-3 pb-3 font-mono text-xs">
      {item.diff.map((d) => (
        <div key={d.field} className="grid gap-x-3 sm:grid-cols-[8rem_1fr_1fr]">
          <dt className="text-muted-foreground">{d.field}</dt>
          <dd>
            <span className="sr-only">{t('drift.before')}: </span>
            <span className="text-tone-danger break-all">{show(d.before)}</span>
          </dd>
          <dd>
            <span className="sr-only">{t('drift.after')}: </span>
            <span className="text-tone-success break-all">{show(d.after)}</span>
          </dd>
        </div>
      ))}
    </dl>
  )
}

function RevertDialog({
  pending,
  busy,
  onCancel,
  onConfirm,
}: Readonly<{
  pending: Pending
  busy: boolean
  onCancel: () => void
  onConfirm: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const [ack, setAck] = useState(false)
  const { plan } = pending
  return (
    <Dialog open onOpenChange={(o) => !o && !busy && onCancel()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>
            {t('drift.revertTitle', { name: pending.item.name })}
          </DialogTitle>
          <DialogDescription>
            {plan.critical
              ? (plan.reason ?? t('drift.criticalDefault'))
              : t('drift.revertBody')}
          </DialogDescription>
        </DialogHeader>
        <ul className="grid gap-1 font-mono text-xs">
          {plan.diff.map((d) => (
            <li key={d.field} className="flex flex-wrap gap-2">
              <span className="text-muted-foreground">{d.field}</span>
              <span>{show(d.before)}</span>
              <span aria-hidden="true">{'->'}</span>
              <span className="font-medium">{show(d.after)}</span>
            </li>
          ))}
        </ul>
        {plan.critical ? (
          <label className="flex items-center gap-2 text-sm">
            <Checkbox
              checked={ack}
              onCheckedChange={(v) => setAck(v === true)}
            />
            {t('drift.understand')}
          </label>
        ) : null}
        <DialogFooter>
          <Button type="button" variant="ghost" onClick={onCancel}>
            {t('cancel')}
          </Button>
          <Button
            type="button"
            variant={plan.critical ? 'destructive' : 'default'}
            disabled={busy || (plan.critical && !ack)}
            onClick={onConfirm}
          >
            {t('drift.revert')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export default function DriftTab({ canWrite }: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const list = useDriftList()
  const act = useDriftAction()
  const [openId, setOpenId] = useState('')
  const [pending, setPending] = useState<Pending | null>(null)
  const [error, setError] = useState('')
  const stepUp = useHubStepUp('cloudflare', (e) => {
    setPending(null)
    setError(hubStepUpMessage(e, t))
  })
  if (list.isPending) return <TableSkeleton columnCount={3} />
  if (list.isError) {
    return (
      <EmptyState
        kind="error"
        icon={<CheckCheckGlassIcon className="size-6" />}
        title={t('drift.loadError')}
        description={list.error.message}
      />
    )
  }
  const items = list.data.items
  if (items.length === 0) {
    return (
      <EmptyState
        icon={<CheckCheckGlassIcon className="size-6" />}
        title={t('drift.emptyTitle')}
        description={t('drift.emptyBody')}
      />
    )
  }
  const run = (item: DriftItem, action: 'adopt' | 'ignore') => {
    setError('')
    act.mutate(
      { item, action },
      {
        onSuccess: () =>
          toast.add({ type: 'success', title: t(`drift.done.${action}`) }),
        onError: (e) => setError(hubStepUpMessage(e, t)),
      },
    )
  }
  // Every revert is previewed first; the dialog applies exactly that plan.
  const preview = (item: DriftItem) => {
    setError('')
    act.mutate(
      { item, action: 'revert', dry_run: true },
      {
        onSuccess: (r) => r.plan && setPending({ item, plan: r.plan }),
        onError: (e) => setError(e.message),
      },
    )
  }
  // A missing step-up grant asks once, then retries this same request.
  const apply = () => {
    if (!pending) return
    const { item, plan } = pending
    void stepUp.run(
      async () => {
        await act.mutateAsync({ item, action: 'revert', dry_run: false })
        setPending(null)
        toast.add({ type: 'success', title: t('drift.done.revert') })
      },
      plan.critical ? plan.reason : undefined,
    )
  }
  const disabled = !canWrite || act.isPending
  return (
    <div className="grid gap-2">
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      ) : null}
      <ul
        aria-label={t('tabs.drift')}
        className="grid gap-0.5 rounded-xl bg-muted/40 p-1.5"
      >
        {items.map((item) => {
          const id = `${item.kind}/${item.cf_id}`
          const open = openId === id
          return (
            <li key={id} className="rounded-lg hover:bg-accent/40">
              <div className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2">
                <button
                  type="button"
                  aria-expanded={open}
                  onClick={() => setOpenId(open ? '' : id)}
                  className="min-w-0 flex-1 truncate rounded-md text-left font-mono text-sm font-medium focus-visible:outline-2 focus-visible:outline-ring"
                >
                  {item.name}
                </button>
                <Badge variant="muted">{t(`drift.kind.${item.kind}`)}</Badge>
                <Badge
                  variant={
                    item.drift_state === 'deleted' ? 'destructive' : 'warning'
                  }
                >
                  {item.drift_state === 'deleted'
                    ? t('drift.deleted')
                    : t('drift.changed')}
                </Badge>
                <ManagedByChip value={item.managed_by} />
                <span className="flex gap-1">
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    disabled={disabled}
                    onClick={() => run(item, 'adopt')}
                  >
                    {t('drift.adopt')}
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    disabled={disabled}
                    onClick={() => run(item, 'ignore')}
                  >
                    {t('drift.ignore')}
                  </Button>
                  {item.kind === 'dns_records' ? (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={disabled}
                      onClick={() => preview(item)}
                    >
                      {t('drift.revert')}
                    </Button>
                  ) : null}
                </span>
              </div>
              {open ? <Diff item={item} /> : null}
            </li>
          )
        })}
      </ul>
      {stepUp.dialog}
      {pending ? (
        <RevertDialog
          key={`${pending.item.kind}/${pending.item.cf_id}`}
          pending={pending}
          busy={act.isPending}
          onCancel={() => setPending(null)}
          onConfirm={apply}
        />
      ) : null}
    </div>
  )
}

// ref: 813da3a4af81
