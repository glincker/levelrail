import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  EllipsisGlassIcon,
  PauseGlassIcon,
  TagGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { toast } from '@/components/ui/toast'
import { useStopOrphanedContainer } from '../queries/containers'
import { ClaimContainerDialog } from './ClaimContainerDialog'
import { RemoveContainerDialog } from './RemoveContainerDialog'

// Row actions for an orphaned (Managed: false) container only: Stop is a
// direct action (reversible, an operator can start it again by hand),
// Remove and Claim each open their own confirm/edit dialog since both
// are one-way (containers.tsx never renders this for a Managed row).
export function ContainerRowActions({ name }: { name: string }) {
  const [confirmRemove, setConfirmRemove] = useState(false)
  const [claiming, setClaiming] = useState(false)
  const stopContainer = useStopOrphanedContainer()
  const { t } = useTranslation('externalClaim')
  const { t: tShared } = useTranslation('uiShared')

  return (
    <div className="flex items-center justify-end gap-1">
      <Button
        type="button"
        variant="outline"
        size="sm"
        aria-label={t('keepLabel', { name })}
        onClick={() => {
          setClaiming(true)
        }}
      >
        <TagGlassIcon size="1.4em" />
        {t('keep')}
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label={tShared('container.actionsFor', { name })}
            />
          }
        >
          <EllipsisGlassIcon size="1.4em" />
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem
            disabled={stopContainer.isPending}
            onClick={() => {
              stopContainer.mutate(name, {
                onSuccess: () => {
                  toast.add({
                    title: tShared('container.stopped', { name }),
                    type: 'success',
                  })
                },
                onError: (error) => {
                  toast.add({ title: error.message, type: 'error' })
                },
              })
            }}
          >
            <PauseGlassIcon size="1.4em" />
            {tShared('container.stop')}
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={() => {
              setConfirmRemove(true)
            }}
          >
            <TrashGlassIcon size="1.4em" />
            {tShared('container.remove')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <RemoveContainerDialog
        containerName={name}
        open={confirmRemove}
        onOpenChange={setConfirmRemove}
      />
      <ClaimContainerDialog
        containerName={name}
        open={claiming}
        onOpenChange={setClaiming}
      />
    </div>
  )
}
