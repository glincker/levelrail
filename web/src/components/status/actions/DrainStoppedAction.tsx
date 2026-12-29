import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { DrainNodeDialog } from '@/components/DrainNodeDialog'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAbilities } from '@/hooks/useAbilities'
import { useNodeListOptional, useUncordonNode } from '@/queries/nodes'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function DrainStoppedAction({ feed }: FixActionProps) {
  // Uncordon and drain are both root routes.
  const allowed = useAbilities().can('root')
  if (!allowed) return null
  return <Stopped id={feed.subject} name={feed.params?.name ?? feed.subject} />
}

function Stopped({ id, name }: { id: string; name: string }) {
  const { t } = useTranslation('statusFix')
  const uncordon = useUncordonNode()
  const refresh = useRefreshFeed()
  const node = useNodeListOptional().data?.find((n) => n.id === id)
  const [confirm, setConfirm] = useState(false)
  const [draining, setDraining] = useState(false)
  return (
    <>
      <Button
        size="sm"
        writeAction
        aria-label={t('drain.uncordonLabel', { name })}
        onClick={() => {
          uncordon.reset()
          setConfirm(true)
        }}
      >
        {t('drain.uncordon')}
      </Button>
      {node && !node.is_local ? (
        <Button
          size="sm"
          variant="outline"
          writeAction
          aria-label={t('drain.againLabel', { name })}
          onClick={() => {
            setDraining(true)
          }}
        >
          {t('drain.again')}
        </Button>
      ) : null}
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title={t('drain.confirmTitle', { name })}
        description={t('drain.confirmBody')}
        confirmLabel={t('drain.uncordon')}
        pending={uncordon.isPending}
        error={uncordon.error?.message}
        onConfirm={() => {
          uncordon.mutate(id, {
            onSuccess: () => {
              setConfirm(false)
              refresh()
            },
          })
        }}
      />
      {draining && node ? (
        <DrainNodeDialog
          node={node}
          control={{
            open: draining,
            onOpenChange: (next) => {
              setDraining(next)
              if (!next) refresh()
            },
            hideTrigger: true,
          }}
        />
      ) : null}
    </>
  )
}

// ref: 6ce70369ce6f
