import { useEffect, useId, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { LayoutTemplateGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, FieldLabel } from '@/components/ui/field'
import { NativeSelect } from '@/components/ui/native-select'
import { TemplateDeployForm } from '../templates/TemplateDeployForm'
import { rememberViewedProject } from '../../lib/createProject'
import { runComposePreview } from '../../queries/composePreviewRun'
import {
  serviceTemplateQueryOptions,
  useServiceTemplates,
  type ServiceTemplateDetail,
} from '../../queries/serviceTemplates'
import type { ComposePreview } from '../../types/compose'

export interface TemplateStaged {
  template: ServiceTemplateDetail
  preview: ComposePreview
}

// Step one: pick an installable template; its services are read through the
// same compose preview the paste flow uses, so the ghost layer is shared.
export function CanvasTemplateDialog({
  onOpenChange,
  onStaged,
}: {
  onOpenChange: (open: boolean) => void
  onStaged: (staged: TemplateStaged) => void
}) {
  const { t } = useTranslation('canvas')
  const uid = useId()
  const queryClient = useQueryClient()
  const list = useServiceTemplates()
  const [id, setId] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const options = (list.data ?? []).filter((tpl) => tpl.installable)

  const preview = async () => {
    setBusy(true)
    setError(null)
    try {
      const template = await queryClient.fetchQuery(
        serviceTemplateQueryOptions(id),
      )
      const result = await runComposePreview(template.compose)
      if (!result.valid || result.services.length === 0) {
        setError(result.errors?.[0] ?? t('template.noServices'))
        return
      }
      onStaged({ template, preview: result })
      onOpenChange(false)
    } catch (err) {
      setError(err instanceof Error ? err.message : t('template.failed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <form
          className="space-y-3"
          noValidate
          onSubmit={(e) => {
            e.preventDefault()
            if (id && !busy) void preview()
          }}
        >
          <DialogHeader>
            <DialogTitle>{t('template.title')}</DialogTitle>
            <DialogDescription>{t('template.description')}</DialogDescription>
          </DialogHeader>
          <Field>
            <FieldLabel htmlFor={`${uid}-tpl`}>{t('template.pick')}</FieldLabel>
            <NativeSelect
              id={`${uid}-tpl`}
              value={id}
              disabled={list.isPending}
              onChange={(e) => setId(e.target.value)}
              aria-describedby={error ? `${uid}-err` : undefined}
              aria-invalid={error !== null}
              className="w-full"
            >
              <option value="">{t('template.placeholder')}</option>
              {options.map((tpl) => (
                <option key={tpl.id} value={tpl.id}>
                  {tpl.name}
                </option>
              ))}
            </NativeSelect>
          </Field>
          {list.error ? (
            <p role="alert" className="text-xs text-destructive">
              {list.error.message}
            </p>
          ) : null}
          {error ? (
            <p
              id={`${uid}-err`}
              role="alert"
              className="text-xs text-destructive"
            >
              {error}
            </p>
          ) : null}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              {t('compose.cancel')}
            </Button>
            <Button type="submit" disabled={!id || busy}>
              {busy ? t('compose.previewing') : t('compose.preview')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

// Step two: ghosts are on the map; the existing install form deploys them.
export function CanvasTemplateReview({
  staged,
  projectId,
  onClose,
}: {
  staged: TemplateStaged
  projectId: string
  onClose: () => void
}) {
  const { t } = useTranslation('canvas')
  const { template, preview } = staged

  // The install form prefills its project from the last viewed one.
  useEffect(() => {
    rememberViewedProject(projectId)
  }, [projectId])

  return (
    <section
      aria-label={t('template.reviewLabel')}
      className="shrink-0 space-y-2 rounded-xl border border-dashed border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-center gap-2">
        <LayoutTemplateGlassIcon className="size-4" aria-hidden="true" />
        <h2 className="text-sm font-medium">
          {t('template.reviewTitle', {
            name: template.name,
            count: preview.services.length,
          })}
        </h2>
        <span className="text-xs text-muted-foreground">
          {t('compose.notCreated')}
        </span>
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="ml-auto"
          onClick={onClose}
        >
          {t('compose.cancel')}
        </Button>
      </div>
      {template.manifest ? (
        <TemplateDeployForm
          manifest={template.manifest}
          capabilities={template.requirements.capabilities}
          database={template.managed_database}
        />
      ) : null}
    </section>
  )
}

// ref: b59816457d81
