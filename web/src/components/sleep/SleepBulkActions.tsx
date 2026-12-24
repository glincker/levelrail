import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { MoonGlassIcon, SunGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { appKeys } from '../../queries/apps'
import { databaseKeys } from '../../queries/databases'
import { sleepFleetKey } from '../../queries/sleepFleet'
import {
  applySleepBulk,
  planSleepBulk,
  type SleepAction,
  type SleepBulkItem,
  type SleepItemStatus,
} from '../../queries/sleepBulk'
import { TruncatedText } from '@/components/ui/TruncatedText'

const STATUS_STYLE: Record<SleepItemStatus, string> = {
  ready: 'text-foreground',
  done: 'text-tone-success',
  skipped: 'text-tone-warning',
  blocked: 'text-tone-warning',
  denied: 'text-destructive',
  not_found: 'text-destructive',
  failed: 'text-destructive',
}

function PlanList({ items }: { items: SleepBulkItem[] }) {
  const { t } = useTranslation('sleepBulk')
  return (
    <ol
      aria-label={t('planLabel')}
      className="max-h-64 divide-y divide-border overflow-auto rounded-md border border-border text-sm"
    >
      {items.map((item, index) => (
        <li
          key={`${item.kind}/${item.name}`}
          className="flex flex-wrap items-baseline gap-x-2 px-3 py-1.5"
        >
          <span className="tabular-nums text-muted-foreground">
            {index + 1}.
          </span>
          <TruncatedText
            as="span"
            text={item.name}
            className="min-w-0 flex-1 truncate font-medium"
          />
          <span className="text-xs text-muted-foreground">
            {t(`kind.${item.kind}`)} · {t('step', { wave: item.wave })}
          </span>
          <span className={STATUS_STYLE[item.status]}>
            {t(`status.${item.status}`)}
          </span>
          {item.reasons.map((r) => (
            <span key={r.code} className="w-full text-xs text-muted-foreground">
              {r.detail}
            </span>
          ))}
          {item.dependents?.length ? (
            <span className="w-full text-xs text-muted-foreground">
              {t('usedBy', { names: item.dependents.join(', ') })}
            </span>
          ) : null}
          {item.hidden_dependents ? (
            <span className="w-full text-xs text-tone-warning">
              {t('hiddenDependents', { count: item.hidden_dependents })}
            </span>
          ) : null}
        </li>
      ))}
    </ol>
  )
}

function SleepBulkDialog({
  action,
  apps,
  databases,
  onClose,
}: {
  action: SleepAction
  apps: string[]
  databases: string[]
  onClose: (applied: boolean) => void
}) {
  const { t } = useTranslation('sleepBulk')
  const queryClient = useQueryClient()
  const request = { action, apps, databases }
  const plan = useQuery({
    queryKey: ['sleep-bulk-plan', action, apps, databases] as const,
    queryFn: () => planSleepBulk(request),
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  })
  const apply = useMutation({
    mutationFn: (hash: string) =>
      applySleepBulk({ ...request, expected_plan_hash: hash }),
    onSuccess: () => {
      for (const queryKey of [appKeys.all, databaseKeys.all, sleepFleetKey]) {
        void queryClient.invalidateQueries({ queryKey })
      }
    },
    // A refused apply usually means the plan moved, so show the current one.
    onError: () => {
      void plan.refetch()
    },
  })
  const result = apply.data
  const items = result?.items ?? plan.data?.items
  const ready = plan.data?.items.filter((i) => i.status === 'ready').length ?? 0
  const error = apply.error ?? plan.error

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !apply.isPending) onClose(result !== undefined)
      }}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t(result ? `${action}.resultsTitle` : `${action}.title`)}
          </DialogTitle>
          <DialogDescription>
            {result
              ? t('summary', {
                  done: result.items.filter((i) => i.status === 'done').length,
                  total: result.items.length,
                })
              : t(`${action}.description`)}
          </DialogDescription>
        </ModalHeader>
        {items ? (
          <PlanList items={items} />
        ) : error ? null : (
          <p role="status" className="text-sm text-muted-foreground">
            {t('checking')}
          </p>
        )}
        {error ? (
          <p role="alert" className="text-sm text-destructive">
            {error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            disabled={apply.isPending}
            onClick={() => {
              onClose(result !== undefined)
            }}
          >
            {result ? t('close') : t('cancel')}
          </Button>
          {result ? null : (
            <Button
              type="button"
              disabled={ready === 0 || apply.isPending || plan.isFetching}
              onClick={() => {
                if (plan.data) apply.mutate(plan.data.plan_hash)
              }}
            >
              {apply.isPending
                ? t('working')
                : t(`${action}.confirm`, { count: ready })}
            </Button>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

/** SleepBulkActions adds Sleep and Wake to a selection bar, always showing the dry run first. */
export function SleepBulkActions({
  apps = [],
  databases = [],
  disabled = false,
  onApplied,
}: {
  apps?: string[]
  databases?: string[]
  disabled?: boolean
  onApplied: () => void
}) {
  const { t } = useTranslation('sleepBulk')
  const [action, setAction] = useState<SleepAction | null>(null)
  return (
    <>
      {(['sleep', 'wake'] as const).map((value) => {
        const Icon = value === 'sleep' ? MoonGlassIcon : SunGlassIcon
        return (
          <Button
            key={value}
            type="button"
            size="sm"
            variant="outline"
            disabled={disabled}
            onClick={() => {
              setAction(value)
            }}
          >
            <Icon size="1.4em" aria-hidden="true" />
            {t(`${value}.button`)}
          </Button>
        )
      })}
      {action ? (
        <SleepBulkDialog
          action={action}
          apps={apps}
          databases={databases}
          onClose={(applied) => {
            setAction(null)
            if (applied) onApplied()
          }}
        />
      ) : null}
    </>
  )
}

// ref: 0de8952438e5
