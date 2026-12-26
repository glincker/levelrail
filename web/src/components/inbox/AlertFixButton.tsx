import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import { alertFix } from '../../lib/alertFix'
import type { InboxEntry } from '../../lib/inboxEntries'
import { useRestartApp } from '../../queries/apps'
import { AlertRuleRunButton } from './AlertRuleRunButton'

/** One primary fix for a firing alert; mutations reuse the app page hooks, so server checks apply. */
export function AlertFixButton({ entry }: Readonly<{ entry: InboxEntry }>) {
  const { t } = useTranslation('inbox')
  const { can } = useAbilities()
  const restart = useRestartApp()
  const [asking, setAsking] = useState(false)
  const fix = alertFix(entry)
  if (!fix || (fix.ability && !can(fix.ability))) return null
  if (fix.kind === 'run') {
    return (
      <AlertRuleRunButton run={fix.run} app={fix.app} ruleId={fix.ruleId} />
    )
  }
  const btn = 'max-sm:min-h-8'
  const label = t(`page.row.${fix.label}`)
  const named = t('page.row.named', { action: label, title: entry.title })

  if (fix.kind === 'link') {
    const link =
      fix.to === '/apps/$name/deploys' && fix.params?.name ? (
        <Link to="/apps/$name/deploys" params={{ name: fix.params.name }} />
      ) : fix.to === '/nodes/$id' && fix.params?.id ? (
        <Link to="/nodes/$id" params={{ id: fix.params.id }} />
      ) : fix.to === '/alerts' ? (
        <Link to="/alerts" />
      ) : (
        <Link to="/domains/certificates" />
      )
    return (
      <Button
        type="button"
        size="sm"
        className={btn}
        aria-label={named}
        render={link}
        nativeButton={false}
      >
        {label}
      </Button>
    )
  }

  const app = fix.app
  const run = () => {
    restart.mutate(app, {
      onSuccess: () => {
        setAsking(false)
        toast.add({
          title: t('page.row.fixRestarted', { app }),
          type: 'success',
        })
      },
      onError: () => {
        setAsking(false)
        toast.add({ title: t('page.row.fixFailed', { app }), type: 'error' })
      },
    })
  }
  return (
    <>
      <Button
        type="button"
        size="sm"
        className={btn}
        aria-label={named}
        disabled={restart.isPending}
        onClick={() => {
          setAsking(true)
        }}
      >
        {label}
      </Button>
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={t('page.row.fixConfirmTitle', { app })}
        description={t('page.row.fixConfirmBody', { app })}
        confirmLabel={t('page.row.fixConfirmLabel')}
        tone={fix.destructive ? 'destructive' : 'default'}
        pending={restart.isPending}
        onConfirm={run}
      />
    </>
  )
}

// ref: aa96ad9ee16b
