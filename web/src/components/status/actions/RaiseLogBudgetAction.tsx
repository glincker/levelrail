import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAbilities } from '@/hooks/useAbilities'
import { useLogBudget, useSetLogBudget } from '@/queries/logBudgets'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

// Mirrors maxLogBudgetMB in internal/api/log_budget.go.
const MAX_BUDGET_MB = 1 << 20

export function RaiseLogBudgetAction({ feed }: FixActionProps) {
  const { can } = useAbilities()
  const { t } = useTranslation('statusFix')
  const [open, setOpen] = useState(false)
  const app = feed.subject
  if (!can('write:sensitive')) return null
  return (
    <>
      <Button
        size="sm"
        aria-label={t('logBudget.label', { name: app })}
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('logBudget.button')}
      </Button>
      {open ? (
        <Confirm
          app={app}
          onClose={() => {
            setOpen(false)
          }}
        />
      ) : null}
    </>
  )
}

function Confirm({ app, onClose }: { app: string; onClose: () => void }) {
  const { t } = useTranslation('statusFix')
  // The budget is only read once the button is used.
  const budget = useLogBudget(app)
  const save = useSetLogBudget(app)
  const refresh = useRefreshFeed()
  if (!budget.data) return <ActionError error={budget.error} />
  const from = Math.max(
    1,
    Math.floor(budget.data.effective_max_bytes / (1 << 20)),
  )
  const to = Math.min(from * 2, MAX_BUDGET_MB)
  return (
    <ConfirmDialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      title={t('logBudget.title', { name: app })}
      description={t('logBudget.description', { from, to })}
      confirmLabel={t('logBudget.button')}
      pending={save.isPending}
      confirmDisabled={to <= from}
      error={save.error?.message}
      onConfirm={() => {
        save.mutate(to, {
          onSuccess: () => {
            onClose()
            refresh()
          },
        })
      }}
    />
  )
}

// ref: 2807881b17dd
