import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAppListOptional } from '../../queries/apps'
import {
  statusPageKeys,
  useCreateStatusComponent,
  useStatusComponents,
} from '../../queries/statusPage'

// Only running apps not listed yet, each under its own name.
export function AddRunningApps() {
  const { t } = useTranslation('statusPage')
  const apps = useAppListOptional()
  const components = useStatusComponents()
  const create = useCreateStatusComponent()
  const queryClient = useQueryClient()
  const [confirming, setConfirming] = useState(false)
  const listed = new Set(
    components.data?.filter((c) => c.kind === 'app').map((c) => c.target),
  )
  const missing = (apps.data ?? [])
    .filter((a) => a.status.variant === 'success' && !listed.has(a.name))
    .map((a) => a.name)
  const addAll = useMutation({
    mutationFn: async (names: string[]) => {
      for (const name of names) {
        await create.mutateAsync({
          kind: 'app',
          target: name,
          display_name: name,
          position: 0,
        })
      }
    },
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: statusPageKeys.all }),
  })
  if (!components.data || missing.length === 0) return null
  return (
    <div className="space-y-1">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={addAll.isPending}
        onClick={() => {
          setConfirming(true)
        }}
      >
        {t('components.addRunning', { n: missing.length })}
      </Button>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('components.addRunningTitle')}
        description={t('components.addRunningBody', {
          names: missing.join(', '),
        })}
        confirmLabel={t('components.addRunningConfirm')}
        onConfirm={() => {
          setConfirming(false)
          addAll.mutate(missing)
        }}
      />
      {addAll.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {addAll.error.message}
        </p>
      ) : null}
    </div>
  )
}

// ref: d62a4f8b7311
