import { useId, useState, type FormEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { ApiError } from '../../lib/apiError'
import { volumeFilesQueryOptions } from '../../queries/volumeFiles'

function validPath(name: string): boolean {
  if (name === '' || name.startsWith('/') || name.endsWith('/')) return false
  return name.split('/').every((part) => part !== '..' && part !== '.')
}

export function NewVolumeFileDialog({
  appName,
  volumeName,
  dir,
  onClose,
  onPicked,
}: {
  appName: string
  volumeName: string
  dir: string
  onClose: () => void
  /** exists is true when the path already holds a file, so it is opened, not created. */
  onPicked: (path: string, exists: boolean) => void
}) {
  const { t } = useTranslation('backups')
  const id = useId()
  const qc = useQueryClient()
  const [name, setName] = useState('')
  const [checking, setChecking] = useState(false)
  const [failure, setFailure] = useState<string | null>(null)
  const trimmed = name.trim()
  const valid = validPath(trimmed)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!valid) return
    const path = dir ? `${dir}/${trimmed}` : trimmed
    const parent = path.split('/').slice(0, -1).join('/')
    setChecking(true)
    setFailure(null)
    try {
      // Saving overwrites silently, so look before offering an empty editor.
      const listing = await qc.fetchQuery({
        ...volumeFilesQueryOptions(appName, volumeName, parent),
        retry: false,
        staleTime: 0,
      })
      onPicked(
        path,
        listing.entries.some((x) => x.path === path),
      )
    } catch (err) {
      if (err instanceof ApiError && err.status === 404) {
        onPicked(path, false)
        return
      }
      setFailure(err instanceof Error ? err.message : String(err))
      setChecking(false)
    }
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => (open ? undefined : onClose())}
      size="sm"
      focusBody
    >
      <form onSubmit={(e) => void submit(e)} className="grid gap-3">
        <ModalHeader>
          <DialogTitle>{t('volumeFiles.newFile')}</DialogTitle>
          <DialogDescription>
            {t('volumeFiles.newFileDescription')}
          </DialogDescription>
        </ModalHeader>
        <div className="space-y-1">
          <Label htmlFor={id}>{t('volumeFiles.newFilePath')}</Label>
          <Input
            id={id}
            value={name}
            onChange={(e) => setName(e.target.value)}
            className="font-mono"
            autoComplete="off"
            spellCheck={false}
            aria-invalid={trimmed !== '' && !valid}
          />
          {trimmed !== '' && !valid ? (
            <p className="text-xs text-destructive">
              {t('volumeFiles.newFileInvalid')}
            </p>
          ) : null}
          {failure ? (
            <p role="alert" className="text-xs text-destructive">
              {t('volumeFiles.newFileCheckFailed', { error: failure })}
            </p>
          ) : null}
        </div>
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('volumeFiles.cancel')}
          </Button>
          <Button type="submit" disabled={!valid || checking}>
            {t('volumeFiles.continue')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 5dca07e70618
