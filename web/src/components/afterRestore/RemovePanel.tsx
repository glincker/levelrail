import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  useRemoveAfterRestore,
  type AfterRestoreItem,
} from '../../queries/afterRestore'

/** Removing is final, so the name is typed and the server compares it again. */
export function RemovePanel({
  item,
  onCancel,
}: {
  item: AfterRestoreItem
  onCancel: () => void
}) {
  const { t } = useTranslation('afterRestore')
  const id = useId()
  const [typed, setTyped] = useState('')
  const remove = useRemoveAfterRestore()

  return (
    <form
      className="space-y-2 rounded-md border p-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (typed === item.name) remove.mutate({ item, confirm: typed })
      }}
    >
      <p>{t('removeNote')}</p>
      <Label htmlFor={id} className="break-all">
        {t('removeLabel', { name: item.name })}
      </Label>
      <Input
        id={id}
        value={typed}
        autoComplete="off"
        onChange={(e) => setTyped(e.target.value)}
      />
      {remove.error ? (
        <p role="alert" className="text-destructive">
          {remove.error.message}
        </p>
      ) : null}
      <div className="flex gap-2">
        <Button type="button" size="sm" variant="outline" onClick={onCancel}>
          {t('cancel')}
        </Button>
        <Button
          type="submit"
          size="sm"
          variant="destructive"
          disabled={typed !== item.name || remove.isPending}
        >
          {remove.isPending ? t('removing') : t('remove')}
        </Button>
      </div>
    </form>
  )
}

// ref: 3404915e7308
