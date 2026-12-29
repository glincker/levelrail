import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import { useDeployNote } from '../../queries/deployNote'
import type { Deployment } from '../../types/deployment'

export function DeployNoteEditor({ d }: Readonly<{ d: Deployment }>) {
  const { t } = useTranslation('deploys')
  const allowed = useCanDeploy()
  const save = useDeployNote(d.app, d.id)
  const [text, setText] = useState(d.note ?? '')

  if (!allowed) {
    return d.note ? <p className="text-sm break-words">{d.note}</p> : null
  }
  return (
    <form
      className="flex items-center gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(text.trim(), {
          onError: (error) =>
            toast.add({
              title: t('note.failed'),
              description: error.message,
              type: 'error',
            }),
        })
      }}
    >
      <Input
        aria-label={t('note.label')}
        placeholder={t('note.placeholder')}
        value={text}
        onChange={(e) => {
          setText(e.target.value)
        }}
      />
      <Button
        type="submit"
        variant="outline"
        size="sm"
        writeAction
        disabled={save.isPending || text.trim() === (d.note ?? '')}
      >
        {t('note.save')}
      </Button>
    </form>
  )
}

// ref: 9a49526eab9e
