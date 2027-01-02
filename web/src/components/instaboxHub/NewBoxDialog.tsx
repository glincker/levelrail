import { useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { needsCard, useCreateBox } from '../../queries/instabox'
import { CardRequired } from '../sandbox/CardRequired'
import { TemplateSelect } from '../sandbox/TemplateSelect'
import { useTemplateChoice } from '../sandbox/useTemplateChoice'
import { isBoxName, TTL_SECONDS, TTLS, type Ttl } from '../sandbox/boxOptions'

export default function NewBoxDialog({
  account,
  onClose,
}: {
  account: string
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('instabox')
  const create = useCreateBox(account)
  const template = useTemplateChoice(account)
  const [name, setName] = useState('')
  const [ttl, setTtl] = useState<Ttl>('30m')
  const badName = name.trim() !== '' && !isBoxName(name.trim())
  const ready = isBoxName(name.trim()) && !create.isPending && !template.loading

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      title={t('newBox.title')}
      subtitle={t('newBox.subtitle')}
    >
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (!ready) return
          create.mutate(
            {
              name: name.trim(),
              ttl_seconds: TTL_SECONDS[ttl],
              ...template.request,
            },
            { onSuccess: onClose },
          )
        }}
      >
        <Field data-invalid={badName}>
          <FieldLabel>{t('newBox.name')}</FieldLabel>
          <Input
            value={name}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
          {badName ? (
            <FieldError>{t('newBox.nameRule')}</FieldError>
          ) : (
            <FieldDescription>{t('newBox.nameRule')}</FieldDescription>
          )}
        </Field>
        {template.loading || template.error || template.templates.length > 0 ? (
          <div className="space-y-1.5">
            <p className="text-sm font-medium">{t('template.label')}</p>
            <TemplateSelect choice={template} className="w-full" />
            {template.selected?.description ? (
              <p className="text-sm text-pretty text-muted-foreground">
                {template.selected.description}
              </p>
            ) : null}
          </div>
        ) : null}
        <div className="space-y-1.5">
          <p className="text-sm font-medium">{t('newBox.lifetime')}</p>
          <SegmentedControl
            aria-label={t('newBox.lifetime')}
            value={ttl}
            onValueChange={setTtl}
            options={TTLS.map((value) => ({
              value,
              label: t(`newBox.ttl.${value}`),
            }))}
          />
        </div>
        {needsCard(create.error) ? (
          <CardRequired />
        ) : create.error ? (
          <p role="alert" className="text-sm text-destructive">
            {create.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button type="submit" disabled={!ready}>
            {create.isPending ? t('newBox.pending') : t('newBox.submit')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: ed66a536d0bd
