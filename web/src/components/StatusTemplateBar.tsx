import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { toast } from '@/components/ui/toast'
import {
  useDeleteStatusTemplate,
  useSaveStatusTemplate,
  useStatusTemplates,
  type StatusIncidentTemplate,
} from '../queries/statusPage'

type Draft = Pick<
  StatusIncidentTemplate,
  'title' | 'status' | 'impact' | 'body'
>

export function StatusTemplateBar({
  draft,
  onApply,
}: {
  draft: Draft
  onApply: (template: StatusIncidentTemplate) => void
}) {
  const { t } = useTranslation('statusPage')
  const { data } = useStatusTemplates()
  const save = useSaveStatusTemplate()
  const remove = useDeleteStatusTemplate()
  const [selectedID, setSelectedID] = useState('')
  const [name, setName] = useState('')
  const list = Array.isArray(data) ? data : []
  const selected = list.find((x) => x.id === selectedID)
  const canSave = name.trim() !== '' && draft.title.trim() !== ''
  const error = save.error ?? remove.error

  function store(id: string | undefined) {
    save.mutate(
      {
        id,
        name: name.trim(),
        title: draft.title.trim(),
        status: draft.status,
        impact: draft.impact,
        body: draft.body.trim(),
      },
      {
        onSuccess: (saved) => {
          setSelectedID(saved.id ?? '')
          toast.add({ title: t('templates.saved'), type: 'success' })
        },
      },
    )
  }

  return (
    <div className="space-y-2 border-b border-border pb-3">
      <div className="flex flex-wrap items-center gap-2">
        <Label htmlFor="si-template">{t('templates.label')}</Label>
        <NativeSelect
          id="si-template"
          value={selected ? selectedID : ''}
          onChange={(e) => {
            const next = list.find((x) => x.id === e.target.value)
            setSelectedID(e.target.value)
            setName(next?.name ?? '')
            if (next) onApply(next)
          }}
        >
          <option value="">{t('templates.none')}</option>
          {list.map((x) => (
            <option key={x.id} value={x.id}>
              {x.name}
            </option>
          ))}
        </NativeSelect>
        <Input
          aria-label={t('templates.name')}
          placeholder={t('templates.name')}
          className="w-48"
          maxLength={140}
          value={name}
          onChange={(e) => {
            setName(e.target.value)
          }}
        />
        <Button
          type="button"
          size="sm"
          variant="outline"
          writeAction
          disabled={!canSave || save.isPending}
          onClick={() => {
            store(selected?.id)
          }}
        >
          {t(selected ? 'templates.update' : 'templates.saveAs')}
        </Button>
        {selected?.id ? (
          <ConfirmAction
            title={t('templates.deleteTitle', { name: selected.name })}
            consequences={[t('templates.deleteWarn')]}
            confirmLabel={t('templates.delete')}
            pending={remove.isPending}
            error={remove.error?.message}
            onConfirm={(close) => {
              remove.mutate(selected.id ?? '', {
                onSuccess: () => {
                  close()
                  setSelectedID('')
                  setName('')
                  toast.add({ title: t('templates.deleted'), type: 'success' })
                },
              })
            }}
            trigger={(open) => (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                writeAction
                onClick={open}
              >
                {t('templates.delete')}
              </Button>
            )}
          />
        ) : null}
      </div>
      {selected ? (
        <p className="text-xs text-muted-foreground">
          {t('templates.status', {
            status: t(`incidents.states.${selected.status}`, {
              defaultValue: selected.status,
            }),
          })}
        </p>
      ) : list.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('templates.empty')}</p>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message}
        </p>
      ) : null}
    </div>
  )
}

// ref: d12ed2f47b04
