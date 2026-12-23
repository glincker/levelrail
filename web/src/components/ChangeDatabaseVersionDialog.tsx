import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PencilGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { DatabaseVersionPicker } from './databaseVersions/DatabaseVersionPicker'
import { toast } from '@/components/ui/toast'
import { useSetDatabaseVersion } from '../queries/databases'

// PUT /api/v1/databases/{name}/version: the API refuses a major change with
// a 409 whose message is shown inline.
export function ChangeDatabaseVersionDialog({
  name,
  engine,
  currentVersion,
}: {
  name: string
  engine: string
  currentVersion: string
}) {
  const { t } = useTranslation('databases')
  const [open, setOpen] = useState(false)
  const [version, setVersion] = useState(currentVersion)
  const setDatabaseVersion = useSetDatabaseVersion()

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (next) {
      setVersion(currentVersion)
    } else {
      setDatabaseVersion.reset()
    }
  }

  const unchanged = version.trim() === currentVersion

  return (
    <>
      <Button
        variant="outline"
        size="xs"
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <PencilGlassIcon className="size-4.5" aria-hidden="true" />
        {t('version.trigger')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={t('version.title', { name })}
        subtitle={t('version.description')}
        focusBody
      >
        <div className="grid gap-4">
          <label className="space-y-1 text-sm font-medium">
            {t('version.label')}
            <DatabaseVersionPicker
              engine={engine}
              value={version}
              placeholder={t('version.placeholder')}
              onChange={setVersion}
            />
          </label>
          <p className="text-xs text-muted-foreground">
            {t(
              engine === 'documentdb'
                ? 'version.documentdbHint'
                : 'version.pgvectorHint',
            )}
          </p>
          {setDatabaseVersion.isError ? (
            <p className="text-sm text-destructive" role="alert">
              {setDatabaseVersion.error.message}
            </p>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                handleOpenChange(false)
              }}
            >
              {t('version.cancel')}
            </Button>
            <Button
              type="button"
              disabled={setDatabaseVersion.isPending || unchanged}
              onClick={() => {
                const next = version.trim()
                setDatabaseVersion.mutate(
                  { name, version: next },
                  {
                    onSuccess: () => {
                      setOpen(false)
                      toast.add({
                        title: t('version.toast', { name, version: next }),
                        type: 'success',
                      })
                    },
                  },
                )
              }}
            >
              {setDatabaseVersion.isPending
                ? t('version.submitting')
                : t('version.submit')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
