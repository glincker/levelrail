import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { RoleGate } from '@/components/ui/RoleGate'
import { toast } from '@/components/ui/toast'
import type { InboxEntry } from '../../lib/inboxEntries'
import {
  inboxRowAction,
  type InboxRowActionPlan,
} from '../../lib/inboxRowAction'
import { isPendingApproval, useTriggerDeploy } from '../../queries/deploys'

export function InboxRowAction({
  entry,
  onDismiss,
}: {
  entry: InboxEntry
  onDismiss: (e: InboxEntry) => void
}) {
  const { t } = useTranslation('inbox')
  const plan = inboxRowAction(entry)
  if (!plan) return null
  const name = (action: string) =>
    t('page.row.named', { action, title: entry.title })
  if (plan.type === 'redeploy') {
    return <RedeployButton plan={plan} entry={entry} onDone={onDismiss} />
  }
  if (plan.type === 'link') {
    const label = t(plan.label === 'fix' ? 'page.fix' : 'page.row.review')
    return (
      <Button
        size="sm"
        variant="outline"
        className="ml-auto"
        aria-label={name(label)}
        render={<Link to={plan.to} />}
        nativeButton={false}
      >
        {label}
      </Button>
    )
  }
  const label = t('page.row.dismiss')
  return (
    <Button
      type="button"
      size="sm"
      variant="ghost"
      className="ml-auto"
      aria-label={name(label)}
      onClick={() => {
        onDismiss(entry)
      }}
    >
      {label}
    </Button>
  )
}

function RedeployButton({
  plan,
  entry,
  onDone,
}: {
  plan: Extract<InboxRowActionPlan, { type: 'redeploy' }>
  entry: InboxEntry
  onDone: (e: InboxEntry) => void
}) {
  const { t } = useTranslation('inbox')
  const [armed, setArmed] = useState(false)
  const trigger = useTriggerDeploy(plan.app)
  const idle = t(plan.rollback ? 'page.row.redeployLastGood' : 'page.retry')
  const label = armed
    ? t(plan.rollback ? 'page.row.confirmRedeploy' : 'page.row.confirmRetry')
    : idle
  const run = () => {
    if (!armed) {
      setArmed(true)
      return
    }
    setArmed(false)
    trigger.mutate(
      { image: plan.image },
      {
        onSuccess: (result) => {
          toast.add({
            title: isPendingApproval(result)
              ? t('page.row.pendingApproval', { app: plan.app })
              : t('page.retryStarted', { app: plan.app }),
            type: 'success',
          })
          onDone(entry)
        },
        onError: (error) => {
          toast.add({ title: error.message, type: 'error' })
        },
      },
    )
  }
  return (
    <span className="ml-auto inline-flex">
      <RoleGate ability="deploy">
        <Button
          type="button"
          size="sm"
          variant={armed ? 'destructive' : 'outline'}
          title={plan.image}
          aria-label={t('page.row.named', {
            action: label,
            title: entry.title,
          })}
          disabled={trigger.isPending}
          onClick={run}
          onBlur={() => {
            setArmed(false)
          }}
          onKeyDown={(ev) => {
            if (ev.key === 'Escape') setArmed(false)
          }}
        >
          {label}
        </Button>
      </RoleGate>
    </span>
  )
}

// ref: c37341f9a573
