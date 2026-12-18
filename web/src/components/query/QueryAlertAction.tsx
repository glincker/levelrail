import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BellGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import type { AlertRuleFormInput } from '@/lib/alertRuleForm'
import type { LogAlertDefaults } from '@/components/CreateLogAlertDialog'

// The dialogs carry every rule kind, so they load only when the action is used.
const RuleDialog = lazy(() =>
  import('@/components/CreateAlertRuleDialog').then((m) => ({
    default: m.CreateAlertRuleDialog,
  })),
)
const LogDialog = lazy(() =>
  import('@/components/CreateLogAlertDialog').then((m) => ({
    default: m.CreateLogAlertDialog,
  })),
)

export type QueryAlertTarget =
  | { kind: 'metric'; appName: string; values: Partial<AlertRuleFormInput> }
  | { kind: 'logs'; appName: string; defaults: LogAlertDefaults }

/** QueryAlertAction opens the existing alert dialog prefilled from the query; saving stays the user's call. */
export function QueryAlertAction({
  target,
  disabledReason,
}: {
  target: QueryAlertTarget | null
  disabledReason: string
}) {
  const { t } = useTranslation('query')
  const [open, setOpen] = useState(false)
  const reasonId = 'query-alert-reason'
  return (
    <>
      <Button
        size="sm"
        variant="outline"
        disabled={target === null}
        aria-describedby={target === null ? reasonId : undefined}
        title={target === null ? disabledReason : undefined}
        onClick={() => setOpen(true)}
      >
        <BellGlassIcon size="1.4em" aria-hidden="true" />
        {t('alert.create')}
      </Button>
      {target === null ? (
        <span id={reasonId} className="sr-only">
          {disabledReason}
        </span>
      ) : null}
      {open && target ? (
        <Suspense fallback={null}>
          {target.kind === 'metric' ? (
            <RuleDialog
              appName={target.appName}
              prefill={target.values}
              onClose={() => setOpen(false)}
            />
          ) : (
            <LogDialog
              appName={target.appName}
              open
              onOpenChange={(o) => setOpen(o)}
              defaults={target.defaults}
            />
          )}
        </Suspense>
      ) : null}
    </>
  )
}

// ref: 48e0001d146b
