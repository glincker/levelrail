import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'

// Opt-in shown once a domain is typed on a create form.
export function CreateHttpsOption({
  domain,
  checked,
  onCheckedChange,
  disabled = false,
}: {
  domain: string
  checked: boolean
  onCheckedChange: (checked: boolean) => void
  disabled?: boolean
}) {
  const id = useId()
  const { t } = useTranslation('https')
  if (!domain.trim()) return null
  return (
    <div className="flex items-start gap-2">
      <Checkbox
        id={id}
        checked={checked}
        disabled={disabled}
        onCheckedChange={(v) => {
          onCheckedChange(v === true)
        }}
      />
      <div className="space-y-0.5">
        <Label htmlFor={id}>{t('createCert.label')}</Label>
        <p className="text-xs text-muted-foreground">{t('createCert.help')}</p>
      </div>
    </div>
  )
}
