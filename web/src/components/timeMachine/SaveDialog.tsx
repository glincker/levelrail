import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { useSaveSnapshot } from '../../queries/timeMachine'

export function SaveDialog({
  onClose,
  onSaved,
}: Readonly<{ onClose: () => void; onSaved: (id: number) => void }>) {
  const { t } = useTranslation('timeMachine')
  const save = useSaveSnapshot()
  const [label, setLabel] = useState('')
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      focusBody
      title={t('save.title')}
      subtitle={t('save.subtitle')}
    >
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate(label.trim(), {
            onSuccess: (s) => {
              toast.add({ title: t('save.done'), type: 'success' })
              onSaved(s.id)
              onClose()
            },
          })
        }}
      >
        <div className="space-y-1.5">
          <Label htmlFor="time-machine-label">{t('save.label')}</Label>
          <Input
            id="time-machine-label"
            value={label}
            onChange={(e) => {
              setLabel(e.target.value)
            }}
          />
        </div>
        {save.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {save.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="ghost" onClick={onClose}>
            {t('restore.cancel')}
          </Button>
          <Button type="submit" disabled={save.isPending}>
            {t('save.submit')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 9574cba1ebb0
