import { useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { FolderGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
import { DialogTrigger } from '@/components/ui/dialog'
import { ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Field, FieldLabel } from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { CreateFlowShell } from './CreateFlowKit'
import { useCreateProject } from '../queries/projects'

// A single name field, nothing else: a project is purely a label
// (internal/api/projects.go's own package doc comment), so there is
// no engine picker, no node placement, no multi-step wizard the way
// CreateResourceWizard needs for apps/databases. Resets on close via
// onOpenChange, the same pattern AddNodeDialog/MoveToNodeDialog/
// MoveToProjectDialog already use for plain useState-backed dialogs
// (react-hook-form-backed forms like CreateAppFields instead reset via
// an effect keyed on the owning dialog's open prop, since reset() there
// isn't a raw setState call).
export function CreateProjectDialog() {
  const [open, setOpen] = useState(false)
  const [name, setName] = useState('')
  const { t } = useTranslation('common')
  const navigate = useNavigate()
  const createProject = useCreateProject()

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setName('')
      createProject.reset()
    }
  }

  function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    const trimmed = name.trim()
    if (!trimmed) {
      return
    }
    createProject.mutate(trimmed, {
      onSuccess: (created) => {
        handleOpenChange(false)
        toast.add({
          title: t('projectsPage.create.created', { name: created.name }),
          type: 'success',
        })
        void navigate({ to: '/projects/$id', params: { id: created.id } })
      },
    })
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        <DialogTrigger render={<Button size="sm" />}>
          <PlusGlassIcon size="1.4em" />
          {t('projectsPage.create.trigger')}
        </DialogTrigger>
      }
      focusBody
      className="menu-surface-solid"
    >
      <CreateFlowShell
        icon={<FolderGlassIcon className="size-5 text-muted-foreground" />}
        title={t('projectsPage.create.title')}
        description={t('projectsPage.create.description')}
        onSubmit={handleSubmit}
        error={createProject.isError ? createProject.error.message : null}
        errorId="project-name-error"
        submitLabel={t('projectsPage.create.submit')}
        submitPendingLabel={t('projectsPage.create.pending')}
        pending={createProject.isPending}
        submitDisabled={name.trim() === ''}
      >
        <Field>
          <FieldLabel htmlFor="project-name">
            {t('projectsPage.create.nameLabel')}
          </FieldLabel>
          <Input
            id="project-name"
            placeholder={t('projectsPage.create.namePlaceholder')}
            aria-invalid={createProject.isError}
            aria-describedby={
              createProject.isError ? 'project-name-error' : undefined
            }
            value={name}
            onChange={(e) => {
              setName(e.target.value)
            }}
            autoFocus
          />
        </Field>
      </CreateFlowShell>
    </ModalShell>
  )
}
