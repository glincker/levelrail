import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PencilGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useLogBudget } from '../../queries/logBudgets'
import { LogBudgetLine } from './LogBudgetLine'
import { LogBudgetEditor } from './LogBudgetEditor'

/** AppLogBudgetField shows and edits one app's log budget on its Logs page. */
export function AppLogBudgetField({ app }: { app: string }) {
  const { t } = useTranslation('logBudgets')
  const isRoot = useIsRoot()
  const budget = useLogBudget(app)
  const [editing, setEditing] = useState(false)
  if (!budget.data) return null
  const { max_mb: maxMb, default_mb: defaultMb } = budget.data
  const effective = maxMb > 0 ? maxMb : defaultMb
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-muted-foreground">
      <span>{t('budgetField')}</span>
      {editing ? (
        <LogBudgetEditor
          app={app}
          initialMb={maxMb}
          onDone={() => setEditing(false)}
        />
      ) : (
        <>
          <span className="tabular-nums text-foreground">
            {effective > 0 ? effective : t('unlimited')}
          </span>
          {isRoot && (
            <Button
              type="button"
              size="icon-sm"
              variant="ghost"
              aria-label={t('editFor', { app })}
              onClick={() => setEditing(true)}
            >
              <PencilGlassIcon size="1.4em" />
            </Button>
          )}
        </>
      )}
      <LogBudgetLine app={app} />
    </div>
  )
}
