import { useId, type SubmitEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import {
  useCompatibleConnections,
  useSavedKey,
  useSetBackupTargetKeys,
} from '../../queries/backupTargets'
import type { BackupTarget } from '../../types/backupTarget'
import { SavedKeyPicker } from './SavedKeyPicker'
import { presetBrand, presetStorage, type PresetId } from './targetPresets'

export function SavedKeyModal({
  target,
  preset,
  onSaved,
  onClose,
}: {
  target: BackupTarget
  preset: PresetId
  onSaved?: () => void
  onClose: () => void
}) {
  const { t } = useTranslation('backupKeys')
  const id = useId()
  const save = useSetBackupTargetKeys()
  const storage = presetStorage(preset)
  const { data, useConnection, setPicked } = useSavedKey(storage)
  const lookup = useCompatibleConnections(storage)
  // Its own key and the one it already borrows are not a switch.
  const candidates = data?.candidates.filter(
    (c) => c.ref !== `backup:${target.id}` && c.ref !== target.connection_ref,
  )
  const chosen = candidates?.some((c) => c.ref === useConnection)
    ? useConnection
    : ''

  function submit(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!chosen || save.isPending) return
    save.mutate(
      { target, use_connection: chosen },
      {
        onSuccess: () => {
          toast.add({
            title: t('useSavedKey.saved', { name: target.name }),
            type: 'success',
          })
          onSaved?.()
          onClose()
        },
      },
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="md"
      title={t('useSavedKey.title', { name: target.name })}
      subtitle={t('useSavedKey.description', { bucket: target.bucket })}
    >
      <form id={id} onSubmit={submit} className="space-y-3">
        {lookup.isPending ? (
          <p className="text-sm text-muted-foreground">
            {t('useSavedKey.loading')}
          </p>
        ) : null}
        {lookup.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {lookup.error.message}
          </p>
        ) : null}
        {data && candidates ? (
          <>
            {candidates.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {t('useSavedKey.none')}
              </p>
            ) : null}
            <SavedKeyPicker
              data={{ ...data, candidates }}
              brand={presetBrand(preset)}
              value={chosen}
              onChange={setPicked}
              allowNew={false}
            />
          </>
        ) : null}
        {save.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {save.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('ownKeys.cancel')}
          </Button>
          <Button type="submit" form={id} disabled={!chosen || save.isPending}>
            {save.isPending ? t('ownKeys.saving') : t('useSavedKey.save')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 2cb5c0308929
