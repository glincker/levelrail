import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

/** Rename one saved board; the name is the only field changed. */
export function RenameBoardDialog({
  name,
  busy,
  onOpenChange,
  onSave,
}: {
  name: string
  busy: boolean
  onOpenChange: (open: boolean) => void
  onSave: (name: string) => void
}) {
  const { t } = useTranslation('dashboard')
  const [value, setValue] = useState(name)
  const next = value.trim()
  return (
    <ModalShell open onOpenChange={onOpenChange} size="md" focusBody>
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (next) onSave(next)
        }}
      >
        <ModalHeader>
          <DialogTitle>{t('manage.renameTitle')}</DialogTitle>
        </ModalHeader>
        <div className="space-y-1.5">
          <Label htmlFor="board-name">{t('manage.name')}</Label>
          <Input
            id="board-name"
            value={value}
            autoFocus
            onChange={(e) => {
              setValue(e.target.value)
            }}
          />
        </div>
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              onOpenChange(false)
            }}
          >
            {t('manage.cancel')}
          </Button>
          <Button type="submit" disabled={busy || !next || next === name}>
            {t('manage.save')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}
