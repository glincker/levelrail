import { useState } from 'react'
import { useMutation, useQueries, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useCanWriteSensitive } from '@/hooks/useCanWriteSensitive'
import { apiRequest } from '@/lib/apiRequest'
import { securityPatchTarget } from '@/lib/securityPatchTarget'
import {
  databaseUpgradeKeys,
  databaseUpgradesQueryOptions,
} from '@/queries/databaseUpgrades'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

interface Patch {
  name: string
  version: string
}

export function ApplySecurityPatchesAction({ feed }: FixActionProps) {
  const { t } = useTranslation('statusFix')
  const canWrite = useCanWriteSensitive()
  const [open, setOpen] = useState(false)
  const names = (feed.params?.names ?? '').split(',').filter(Boolean)
  if (!canWrite || names.length === 0) return null
  return (
    <>
      <Button
        size="sm"
        writeAction
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('patches.button')}
      </Button>
      {open ? (
        <PatchDialog
          names={names}
          onClose={() => {
            setOpen(false)
          }}
        />
      ) : null}
    </>
  )
}

function PatchDialog({
  names,
  onClose,
}: {
  names: string[]
  onClose: () => void
}) {
  const { t } = useTranslation('statusFix')
  const queryClient = useQueryClient()
  const refresh = useRefreshFeed()
  const upgrades = useQueries({
    queries: names.map((name) => databaseUpgradesQueryOptions(name)),
  })
  const plan: Patch[] = []
  const lines = names.map((name, i) => {
    const q = upgrades[i]
    if (!q || q.isPending) return { name, text: t('patches.reading', { name }) }
    if (!q.data) {
      return {
        name,
        text: t('patches.unreadable', { name, error: q.error?.message ?? '' }),
      }
    }
    const pick = securityPatchTarget(q.data)
    if ('skip' in pick) {
      return {
        name,
        text: t(`patches.skip.${pick.skip}`, { name, detail: pick.detail }),
      }
    }
    plan.push({ name, version: pick.target.version })
    return {
      name,
      text: t('patches.line', {
        name,
        from: q.data.version,
        to: pick.target.version,
      }),
    }
  })

  // One failure must not stop the rest.
  const apply = useMutation({
    meta: { errorToast: false },
    mutationFn: async (patches: Patch[]) => {
      const failed: string[] = []
      for (const p of patches) {
        try {
          await apiRequest(
            `/api/v1/databases/${encodeURIComponent(p.name)}/upgrade-now`,
            {
              method: 'POST',
              body: { version: p.version, confirm: p.name },
              fallbackMessage: 'upgrade failed',
            },
          )
        } catch (err) {
          failed.push(`${p.name} (${err instanceof Error ? err.message : ''})`)
        }
        void queryClient.invalidateQueries({
          queryKey: databaseUpgradeKeys.detail(p.name),
        })
      }
      refresh()
      if (failed.length > 0) {
        throw new Error(
          t('patches.failed', {
            started: patches.length - failed.length,
            names: failed.join(', '),
          }),
        )
      }
      return patches.length
    },
    onSuccess: (count) => {
      toast.add({ title: t('patches.started', { count }), type: 'success' })
      onClose()
    },
  })

  return (
    <ConfirmDialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      title={t('patches.confirmTitle')}
      description={t('patches.confirmBody')}
      confirmLabel={t('patches.button')}
      pending={apply.isPending}
      confirmDisabled={plan.length === 0 || upgrades.some((q) => q.isPending)}
      error={apply.error?.message ?? null}
      onConfirm={() => {
        apply.mutate(plan)
      }}
    >
      <ul className="max-h-48 space-y-1 overflow-y-auto text-sm">
        {lines.map((l) => (
          <li key={l.name} className="break-words">
            {l.text}
          </li>
        ))}
      </ul>
    </ConfirmDialog>
  )
}

// ref: 041e992423b3
