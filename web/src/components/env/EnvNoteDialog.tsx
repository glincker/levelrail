import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Textarea } from '@/components/ui/textarea'
import { useSaveEnvNote } from '../../queries/envNotes'

// Matches the server's cap.
const MAX_NOTE = 280

export default function EnvNoteDialog({
  app,
  envKey,
  note,
  onClose,
}: Readonly<{
  app: string
  envKey: string
  note: string
  onClose: () => void
}>) {
  const { t } = useTranslation('envEditor')
  const [text, setText] = useState(note)
  const save = useSaveEnvNote(app)
  const formId = useId()
  const hintId = useId()
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      title={t('note.title', { key: envKey })}
      focusBody
      keepOpenOnOutsidePress={text !== note}
    >
      <form
        id={formId}
        className="space-y-2"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate({ key: envKey, note: text }, { onSuccess: onClose })
        }}
      >
        <Textarea
          aria-label={t('note.label')}
          aria-describedby={hintId}
          placeholder={t('note.placeholder')}
          maxLength={MAX_NOTE}
          rows={3}
          value={text}
          onChange={(e) => {
            setText(e.target.value)
          }}
        />
        <p id={hintId} className="text-xs text-muted-foreground">
          {t('note.hint')}
        </p>
        {save.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {save.error.message}
          </p>
        ) : null}
      </form>
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('note.cancel')}
        </Button>
        <Button
          type="submit"
          form={formId}
          disabled={text.trim() === note || save.isPending}
        >
          {save.isPending ? t('note.saving') : t('note.save')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}
