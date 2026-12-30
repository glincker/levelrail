import { useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CopyGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { toast, toastAction } from '@/components/ui/toast'
import { useTriggerCloneRestore } from '../queries/cloneRestore'
import { useDatabases } from '../queries/databases'
import { useProjectListOptional } from '../queries/projects'
import { NO_PROJECT_VALUE, ProjectSelectField } from './PlacementFields'
import type { BackupHistoryRecord } from '../types/backupHistory'

// The first free "<name>-staging", numbered from 2 when taken.
function stagingName(source: string, taken: readonly string[]): string {
  const base = `${source}-staging`
  let name = base
  for (let i = 2; taken.includes(name); i++) name = `${base}-${i}`
  return name
}

// One succeeded backup's "restore as new database" action, the safe
// alternative to RestoreBackupDialog's in-place restore: creates a
// brand-new database and restores this backup into it, never touching
// databaseName's own live data. Rendered alongside RestoreBackupDialog in
// the same backup history row (BackupsSection.tsx), a deliberately
// separate action rather than a mode flag on the same button/endpoint:
// this is safe enough to not need RestoreBackupDialog's "type the name to
// confirm" gate, and conflating the two behind one control would make the
// safe action look as dangerous as the destructive one, or worse, make
// the destructive one look as safe as this one.
export function CloneRestoreDialog({
  databaseName,
  backup,
}: {
  databaseName: string
  backup: BackupHistoryRecord
}) {
  const [open, setOpen] = useState(false)
  // null means untouched, so the suggestion shows and follows the list as it loads.
  const [typedName, setNewName] = useState<string | null>(null)
  const [project, setProject] = useState(NO_PROJECT_VALUE)
  const triggerCloneRestore = useTriggerCloneRestore(databaseName)
  const projectList = useProjectListOptional()
  const projects = projectList.data ?? []
  const databases = useDatabases(open)
  const navigate = useNavigate()
  const { t } = useTranslation('backups')
  const newName =
    typedName ??
    stagingName(
      databaseName,
      (databases.data ?? []).map((d) => d.name),
    )

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setNewName(null)
      setProject(NO_PROJECT_VALUE)
      triggerCloneRestore.reset()
    }
  }

  const trimmedName = newName.trim()
  const canSubmit = trimmedName.length > 0 && trimmedName !== databaseName

  return (
    <>
      <Button
        variant="outline"
        size="sm"
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <CopyGlassIcon className="size-5" aria-hidden="true" />
        Restore as new
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title="Restore as a new database"
        subtitle={
          <>
            Creates a brand-new database and restores this backup into it.
            &ldquo;{databaseName}&rdquo;&apos;s own live data is never touched.
          </>
        }
        focusBody
      >
        <div className="grid gap-4">
          <Field>
            <FieldLabel htmlFor="clone-restore-new-name">
              New database name
            </FieldLabel>
            <Input
              id="clone-restore-new-name"
              placeholder={`e.g. ${databaseName}-staging`}
              autoComplete="off"
              spellCheck={false}
              value={newName}
              onChange={(event) => {
                setNewName(event.target.value)
              }}
            />
          </Field>
          <ProjectSelectField
            idPrefix="clone-restore"
            projects={projects}
            value={project}
            onValueChange={setProject}
          />
          {triggerCloneRestore.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {triggerCloneRestore.error.message}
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
              Cancel
            </Button>
            <Button
              type="button"
              disabled={!canSubmit || triggerCloneRestore.isPending}
              onClick={() => {
                triggerCloneRestore.mutate(
                  {
                    backup_id: backup.id,
                    new_name: trimmedName,
                    project_id:
                      project === NO_PROJECT_VALUE ? undefined : project,
                  },
                  {
                    onSuccess: (created) => {
                      setOpen(false)
                      setNewName(null)
                      setProject(NO_PROJECT_VALUE)
                      toast.add({
                        title: `Restoring backup into "${created.new_database_name}".`,
                        description:
                          'This creates and starts the new database, then restores this backup into it once it is up.',
                        type: 'success',
                        actionProps: toastAction(
                          t('cloneRestore.openDatabase'),
                          () => {
                            void navigate({
                              to: '/databases/$name',
                              params: { name: created.new_database_name },
                            })
                          },
                        ),
                      })
                    },
                    onError: (error) => {
                      toast.add({
                        title: 'Could not start restore.',
                        description: error.message,
                        type: 'error',
                      })
                    },
                  },
                )
              }}
            >
              {triggerCloneRestore.isPending
                ? 'Starting...'
                : 'Restore as new database'}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
