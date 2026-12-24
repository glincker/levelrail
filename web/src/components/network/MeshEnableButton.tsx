import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button, buttonVariants } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  useMeshSettings,
  useUpdateMeshSettings,
} from '../../queries/meshSettings'

const NS = 'general.sections.multiServer.network'

/** Turns the private network on from an empty state, or says what still blocks it. */
export function MeshEnableButton({
  onEnabled,
  showChecksLink = false,
}: {
  onEnabled?: () => void
  /** Off on the network page itself, where the checks are already on screen. */
  showChecksLink?: boolean
}) {
  const { t } = useTranslation('settingsSections')
  const { t: ti } = useTranslation('inlineSettings')
  const isRoot = useIsRoot()
  const { data: settings } = useMeshSettings()
  const update = useUpdateMeshSettings()
  const [confirming, setConfirming] = useState(false)
  if (!settings) return null

  const pinned = settings.source === 'env'
  const note = pinned
    ? ti('mesh.pinned', { envVar: settings.env_var })
    : settings.configured
      ? settings.restart_required
        ? t(`${NS}.restart`)
        : (settings.start_error ?? null)
      : settings.can_enable
        ? null
        : t(`${NS}.blocked`)
  const canEnable =
    isRoot && !pinned && !settings.configured && settings.can_enable

  return (
    <div className="flex flex-col items-center gap-2">
      {note ? <p className="text-sm text-muted-foreground">{note}</p> : null}
      <div className="flex flex-wrap items-center justify-center gap-2">
        {canEnable ? (
          <Button
            type="button"
            size="sm"
            onClick={() => {
              update.reset()
              setConfirming(true)
            }}
          >
            {t(`${NS}.enable`)}
          </Button>
        ) : null}
        {showChecksLink ? (
          <Link
            to="/network"
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            {t(`${NS}.checks`)}
          </Link>
        ) : null}
      </div>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t(`${NS}.enableTitle`)}
        description={t(`${NS}.enableBody`)}
        confirmLabel={t(`${NS}.enable`)}
        pending={update.isPending}
        error={update.error?.message}
        onConfirm={() => {
          update.mutate(
            { enabled: true },
            {
              onSuccess: () => {
                setConfirming(false)
                toast.add({
                  type: 'success',
                  title: t('general.sections.multiServer.saved'),
                })
                onEnabled?.()
              },
            },
          )
        }}
      />
    </div>
  )
}

// ref: a3f02f68bd43
