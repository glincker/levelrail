import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { PencilGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { DatabaseVersionPicker } from './databaseVersions/DatabaseVersionPicker'
import { toast } from '@/components/ui/toast'
import { useSetDatabaseVersion } from '../queries/databases'

// The 409 names the refused parameters and the flag that drops them.
function refusedParams(message: string): string[] {
  if (!message.includes('drop_incompatible_params')) return []
  const list = /^engine parameters (.+?) are not valid/.exec(message)?.[1]
  return list ? list.split(', ') : []
}

const MAJOR_UPGRADE_ENGINES = new Set(['postgres', 'mysql', 'mariadb'])

function leadingMajor(version: string): number {
  return Number.parseInt(version.replace(/^v/, ''), 10)
}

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
  const error = setDatabaseVersion.error
  // The list only applies to the version that was refused.
  const refused =
    error && setDatabaseVersion.variables.version === version.trim()
      ? refusedParams(error.message)
      : []

  // The server's refusal names the major-upgrade endpoint.
  const needsMajorUpgrade =
    !!error &&
    MAJOR_UPGRADE_ENGINES.has(engine) &&
    error.message.includes('major-upgrade') &&
    leadingMajor(setDatabaseVersion.variables.version) >
      leadingMajor(currentVersion)

  function submit(dropIncompatibleParams: boolean) {
    const next = version.trim()
    setDatabaseVersion.mutate(
      { name, version: next, dropIncompatibleParams },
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
  }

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
          {!unchanged && version.trim() !== '' ? (
            <p className="text-sm" role="status">
              {t('version.downtime', { name, version: version.trim() })}
            </p>
          ) : null}
          {setDatabaseVersion.isError ? (
            <p className="text-sm text-destructive" role="alert">
              {needsMajorUpgrade
                ? t('version.majorRefused')
                : setDatabaseVersion.error.message}
            </p>
          ) : null}
          {needsMajorUpgrade ? (
            <Button
              size="sm"
              variant="outline"
              className="justify-self-start"
              nativeButton={false}
              render={
                <Link
                  to="/databases/$name/upgrades"
                  params={{ name }}
                  onClick={() => {
                    handleOpenChange(false)
                  }}
                />
              }
            >
              {t('version.planMajor')}
            </Button>
          ) : null}
          {refused.length > 0 ? (
            <div className="space-y-2 rounded-md border border-border p-3 text-sm">
              <p>{t('version.dropIntro')}</p>
              <ul className="list-disc pl-5 font-mono text-xs">
                {refused.map((param) => (
                  <li key={param}>{param}</li>
                ))}
              </ul>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={setDatabaseVersion.isPending}
                onClick={() => {
                  submit(true)
                }}
              >
                {t('version.dropContinue')}
              </Button>
            </div>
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
                submit(false)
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
