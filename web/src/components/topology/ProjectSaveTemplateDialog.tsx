import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from '@tanstack/react-router'
import { PackageGlassIcon } from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { toast, toastAction } from '@/components/ui/toast'
import { useSaveProjectAsTemplate } from '../../queries/customTemplates'

// Saves the whole project's config as a reusable template; the server
// strips secret values and domains, so nothing sensitive is sent or shown.
export default function ProjectSaveTemplateDialog({
  projectId,
}: {
  projectId: string
}) {
  const { t } = useTranslation('infraCanvas')
  const [open, setOpen] = useState(false)
  const [name, setName] = useState('')
  const navigate = useNavigate()
  const save = useSaveProjectAsTemplate()
  const trimmed = name.trim()

  function submit(e: React.FormEvent) {
    e.preventDefault()
    if (!trimmed) return
    save.mutate(
      { projectId, request: { name: trimmed } },
      {
        onSuccess: (tpl) => {
          setOpen(false)
          toast.add({
            title: t('saveTemplate.saved', { name: tpl.name }),
            type: 'success',
            actionProps: toastAction(t('saveTemplate.view'), () => {
              void navigate({ to: '/templates/$id', params: { id: tpl.id } })
            }),
          })
        },
      },
    )
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) save.reset()
      }}
      size="sm"
      trigger={
        <DialogTrigger
          render={
            <Button
              type="button"
              variant="outline"
              size="sm"
              title={t('saveTemplate.trigger')}
            />
          }
        >
          <PackageGlassIcon className="size-4" aria-hidden="true" />
          <span className="max-xl:sr-only">{t('saveTemplate.trigger')}</span>
        </DialogTrigger>
      }
      focusBody
    >
      <form onSubmit={submit} className="space-y-4">
        <ModalHeader>
          <DialogTitle>{t('saveTemplate.title')}</DialogTitle>
          <DialogDescription>{t('saveTemplate.description')}</DialogDescription>
        </ModalHeader>
        <label className="block space-y-1.5 text-sm">
          <span className="font-medium">{t('saveTemplate.name')}</span>
          <Input
            value={name}
            onChange={(e) => {
              setName(e.target.value)
            }}
            required
            aria-invalid={trimmed === ''}
          />
        </label>
        {save.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {save.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="ghost"
            onClick={() => {
              setOpen(false)
            }}
          >
            {t('saveTemplate.cancel')}
          </Button>
          <Button type="submit" disabled={save.isPending || trimmed === ''}>
            {save.isPending
              ? t('saveTemplate.saving')
              : t('saveTemplate.submit')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: fe18517c573b
