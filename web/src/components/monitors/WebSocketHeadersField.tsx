import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'

export function WebSocketHeadersField({
  value,
  storedNames,
  clear,
  onChange,
  onClear,
}: {
  value: string
  storedNames: string[]
  clear: boolean
  onChange: (next: string) => void
  onClear: (next: boolean) => void
}) {
  const { t } = useTranslation('monitors')
  const id = useId()
  return (
    <div className="basis-full space-y-1">
      <Label htmlFor={`${id}-headers`}>{t('form.steps.headers')}</Label>
      <Textarea
        id={`${id}-headers`}
        autoComplete="off"
        spellCheck={false}
        placeholder={
          storedNames.length
            ? t('form.steps.stored')
            : 'Authorization: Bearer token'
        }
        value={value}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
      {storedNames.length ? (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <span className="break-all">
            {t('form.steps.headerNames', { names: storedNames.join(', ') })}
          </span>
          <span className="flex items-center gap-2">
            <Checkbox
              id={`${id}-clear`}
              checked={clear}
              onCheckedChange={onClear}
            />
            <Label htmlFor={`${id}-clear`}>
              {t('form.steps.clearHeaders')}
            </Label>
          </span>
        </div>
      ) : null}
    </div>
  )
}

// ref: 73e48a244205
