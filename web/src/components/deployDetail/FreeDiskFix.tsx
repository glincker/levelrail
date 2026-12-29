import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { BroomGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { appDetailQueryOptions } from '../../queries/apps'
import { useTriggerSystemPrune } from '../../queries/systemPrune'

export interface FreeDiskFixProps {
  appName: string
  // Builds run on this server, so only later stages follow the app's node.
  buildFailed: boolean
  onRetry: () => void
}

/** Cleans this server's Docker storage and retries; another node is linked instead. */
export function FreeDiskFix({
  appName,
  buildFailed,
  onRetry,
}: FreeDiskFixProps) {
  const t = useUntypedNamespaceT('connectSetup')
  const [open, setOpen] = useState(false)
  const prune = useTriggerSystemPrune()
  const { data: app, isPending } = useQuery(appDetailQueryOptions(appName))
  const nodeId = buildFailed ? undefined : app?.node_id

  // Without the app its node is unknown, so cleaning this server could miss.
  if (!buildFailed && (isPending || !app)) return null
  if (nodeId) {
    return (
      <Button
        size="sm"
        render={<Link to="/nodes/$id" params={{ id: nodeId }} />}
      >
        <BroomGlassIcon size="1.4em" aria-hidden="true" />
        {t('deployNext.disk.nodeAction')}
      </Button>
    )
  }
  return (
    <>
      <Button
        type="button"
        size="sm"
        onClick={() => {
          prune.reset()
          setOpen(true)
        }}
      >
        <BroomGlassIcon size="1.4em" aria-hidden="true" />
        {t('deployNext.disk.action')}
      </Button>
      <ModalShell open={open} onOpenChange={setOpen} size="sm" focusBody>
        <div className="grid gap-4">
          <ModalHeader>
            <DialogTitle>{t('deployNext.disk.confirmTitle')}</DialogTitle>
            <DialogDescription>
              {t('deployNext.disk.confirmBody')}
            </DialogDescription>
          </ModalHeader>
          {prune.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {prune.error.message}
            </p>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setOpen(false)
              }}
            >
              {t('deployNext.disk.cancel')}
            </Button>
            <Button
              type="button"
              disabled={prune.isPending}
              onClick={() => {
                prune.mutate(undefined, {
                  onSuccess: () => {
                    setOpen(false)
                    onRetry()
                  },
                })
              }}
            >
              {prune.isPending
                ? t('deployNext.disk.working')
                : t('deployNext.disk.action')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}

// ref: 4647c18aad5a
