import { useState } from 'react'
import { LayersGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
import { DialogTrigger } from '@/components/ui/dialog'
import { ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Field, FieldLabel } from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { CreateFlowShell } from './CreateFlowKit'
import { useTranslation } from 'react-i18next'
import {
  useCreateEnvironment,
  useEnvironmentListOptional,
} from '../queries/environments'

// A single name field, mirroring CreateProjectDialog: an environment is
// a staging/production-style label scoped to one project, tagged onto
// an app via MoveToEnvironmentDialog. Protected can also be toggled
// later from the environment's own detail page
// (ProtectedEnvironmentToggle), this is just a convenience to set it at
// creation time for an operator who already knows this will be
// production.
export function CreateEnvironmentDialog({ projectId }: { projectId: string }) {
  const [open, setOpen] = useState(false)
  const [name, setName] = useState('')
  const [protectedFlag, setProtectedFlag] = useState(false)
  const createEnvironment = useCreateEnvironment(projectId)
  const { t } = useTranslation('environments')
  const { data: existing } = useEnvironmentListOptional(projectId)
  const taken = (Array.isArray(existing) ? existing : []).some(
    (e) => e.name.toLowerCase() === name.trim().toLowerCase(),
  )

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setName('')
      setProtectedFlag(false)
      createEnvironment.reset()
    }
  }

  function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    const trimmed = name.trim()
    if (!trimmed || taken) {
      return
    }
    createEnvironment.mutate(
      { name: trimmed, protected: protectedFlag },
      {
        onSuccess: (created) => {
          handleOpenChange(false)
          toast.add({
            title: t('create.created', { name: created.name }),
            type: 'success',
          })
        },
      },
    )
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        <DialogTrigger render={<Button size="sm" variant="outline" />}>
          <PlusGlassIcon size="1.4em" />
          {t('create.title')}
        </DialogTrigger>
      }
      focusBody
    >
      <CreateFlowShell
        icon={<LayersGlassIcon className="size-5 text-muted-foreground" />}
        title={t('create.title')}
        description={t('create.description')}
        onSubmit={handleSubmit}
        error={
          taken
            ? t('create.taken')
            : createEnvironment.isError
              ? createEnvironment.error.message
              : null
        }
        submitLabel={t('create.submit')}
        submitPendingLabel={t('create.pending')}
        pending={createEnvironment.isPending}
        submitDisabled={name.trim() === '' || taken}
      >
        <Field>
          <FieldLabel htmlFor="environment-name">{t('create.name')}</FieldLabel>
          <Input
            id="environment-name"
            placeholder={t('create.placeholder')}
            aria-invalid={taken}
            value={name}
            onChange={(e) => {
              setName(e.target.value)
            }}
            autoFocus
          />
        </Field>

        <label className="flex items-center gap-2 text-sm">
          <Checkbox
            checked={protectedFlag}
            onCheckedChange={(checked) => {
              setProtectedFlag(checked === true)
            }}
          />
          {t('create.protected')}
        </label>
      </CreateFlowShell>
    </ModalShell>
  )
}
