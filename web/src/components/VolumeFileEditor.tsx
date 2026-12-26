import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { useUploadVolumeFile, useVolumeFileText } from '../queries/volumeFiles'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useDiscardConfirm } from '@/hooks/useUnsavedGuard'

export function VolumeFileEditor({
  appName,
  volumeName,
  path,
  onClose,
  create = false,
}: {
  appName: string
  volumeName: string
  path: string
  onClose: () => void
  /** The file does not exist yet: start empty and read nothing. */
  create?: boolean
}) {
  const { t } = useTranslation('backups')
  const { data, isLoading, error } = useVolumeFileText(
    appName,
    volumeName,
    path,
    !create,
  )
  const save = useUploadVolumeFile(appName, volumeName)
  const [edited, setEdited] = useState<string | null>(null)
  const text = edited ?? data ?? ''
  const ready = create || data !== undefined
  const failure = error ?? save.error
  const dirty = edited !== null && edited !== data
  const discard = useDiscardConfirm(dirty, onClose)

  return (
    <div className="space-y-2 rounded-lg border p-3">
      <TruncatedText
        as="p"
        text={t('volumeFiles.editing', { path })}
        className="truncate font-mono text-xs text-muted-foreground"
      />
      {failure ? (
        <p role="alert" className="text-sm text-destructive">
          {failure.message}
        </p>
      ) : null}
      <Textarea
        aria-label={t('volumeFiles.editorLabel', { path })}
        className="min-h-48 font-mono text-xs"
        spellCheck={false}
        disabled={isLoading || !ready}
        value={text}
        onChange={(e) => setEdited(e.target.value)}
      />
      <div className="flex justify-end gap-2">
        <Button variant="outline" size="sm" onClick={discard.requestClose}>
          {t('volumeFiles.cancel')}
        </Button>
        <Button
          size="sm"
          disabled={save.isPending || !ready}
          onClick={() =>
            save.mutate(
              { path, file: new File([text], 'edit.txt') },
              { onSuccess: onClose },
            )
          }
        >
          {t('volumeFiles.save')}
        </Button>
      </div>
      {discard.node}
    </div>
  )
}

// ref: cf6cc9cb893a
