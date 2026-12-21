import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { RoleGate } from '@/components/ui/RoleGate'
import { toast } from '@/components/ui/toast'
import type { InboxEntry } from '../../lib/inboxEntries'
import { useMarkInboxRead } from '../../queries/inbox'
import { useCreateSilence } from '../../queries/alertNoise'
import { AlertCauseLine } from './AlertCauseLine'
import { AlertFixButton } from './AlertFixButton'
import { INBOX_SNOOZE_DURATION, alertScope, isFiringAlert } from './alertScope'

/** Ack, snooze and open for one firing alert; 44 px targets below sm, no hover only controls. */
export function InboxAlertActions({ entry }: Readonly<{ entry: InboxEntry }>) {
  const { t } = useTranslation('inbox')
  const scope = alertScope(entry)
  const mark = useMarkInboxRead()
  const silence = useCreateSilence()
  // Optimistic flags: flipped on click, rolled back when the request fails.
  const [acked, setAcked] = useState(false)
  const [snoozed, setSnoozed] = useState(false)
  const isAcked = acked || entry.read
  if (!isFiringAlert(entry)) return null

  const named = (action: string) =>
    t('page.row.named', { action, title: entry.title })
  const target = openTarget(scope)
  const btn = 'min-h-11 sm:min-h-0'

  const ack = () => {
    setAcked(true)
    mark.mutate(
      { ids: [entry.id] },
      {
        onSuccess: () => {
          toast.add({ title: t('page.row.acked'), type: 'success' })
        },
        onError: () => {
          setAcked(false)
          toast.add({ title: t('page.row.ackFailed'), type: 'error' })
        },
      },
    )
  }
  const snooze = () => {
    if (!scope) return
    setSnoozed(true)
    silence.mutate(
      {
        matchers: {
          rule_ids: [scope.ruleId],
          ...(scope.app ? { apps: [scope.app] } : {}),
          ...(!scope.app && scope.node ? { nodes: [scope.node] } : {}),
        },
        duration: INBOX_SNOOZE_DURATION,
        reason: t('page.row.snoozeReason'),
      },
      {
        onSuccess: () => {
          toast.add({ title: t('page.row.snoozed'), type: 'success' })
        },
        onError: () => {
          setSnoozed(false)
          toast.add({ title: t('page.row.snoozeFailed'), type: 'error' })
        },
      },
    )
  }

  return (
    <div className="flex flex-col gap-1.5">
      <AlertCauseLine entry={entry} />
      <div
        role="group"
        aria-label={t('page.row.actions', { title: entry.title })}
        className="flex flex-wrap items-center gap-2"
      >
        <AlertFixButton entry={entry} />
        <RoleGate ability="write">
          <Button
            type="button"
            size="sm"
            variant="outline"
            className={btn}
            aria-label={named(t('page.row.ack'))}
            aria-pressed={isAcked}
            disabled={isAcked}
            onClick={ack}
          >
            {isAcked ? t('page.row.ackedShort') : t('page.row.ack')}
          </Button>
        </RoleGate>
        {scope ? (
          <RoleGate ability="write">
            <Button
              type="button"
              size="sm"
              variant="outline"
              className={btn}
              aria-label={named(t('page.row.snooze'))}
              aria-pressed={snoozed}
              disabled={snoozed}
              onClick={snooze}
            >
              {snoozed ? t('page.row.snoozedShort') : t('page.row.snooze')}
            </Button>
          </RoleGate>
        ) : null}
        {target ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className={btn}
            aria-label={named(t('page.row.openApp'))}
            render={<Link to={target.to} params={target.params} />}
            nativeButton={false}
          >
            {t('page.row.openApp')}
          </Button>
        ) : null}
      </div>
    </div>
  )
}

// Known app forms only; anything else hides Open app rather than guessing a route.
function openTarget(scope: ReturnType<typeof alertScope>) {
  if (!scope) return null
  const dbName = scope.app.startsWith('database:')
    ? scope.app.slice('database:'.length)
    : ''
  if (dbName) return { to: '/databases/$name', params: { name: dbName } }
  if (scope.app.includes(':')) return null
  if (scope.app) return { to: '/apps/$name', params: { name: scope.app } }
  if (scope.node) return { to: '/nodes/$id', params: { id: scope.node } }
  return null
}

// ref: dcadedbf38ec
