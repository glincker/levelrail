import { useTranslation } from 'react-i18next'
import { Share2GlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { declareNetwork, undeclaredNetworks } from '../lib/composeNetworks'

// One button per network the compose check says is not declared.
export function UndeclaredNetworkFix({
  messages,
  yaml,
  onChange,
}: Readonly<{
  messages: string[]
  yaml: string
  onChange: (yaml: string) => void
}>) {
  const { t } = useTranslation('compose')
  const fixes = undeclaredNetworks(messages).flatMap((name) => {
    const next = declareNetwork(yaml, name)
    return next === null ? [] : [{ name, next }]
  })
  if (fixes.length === 0) return null
  return (
    <div className="space-y-1">
      <div className="flex flex-wrap gap-2">
        {fixes.map(({ name, next }) => (
          <Button
            key={name}
            type="button"
            size="sm"
            variant="outline"
            onClick={() => onChange(next)}
          >
            <Share2GlassIcon size="1.4em" aria-hidden="true" />
            {t('networkFix.declare', { name })}
          </Button>
        ))}
      </div>
      <p className="text-xs text-muted-foreground">{t('networkFix.hint')}</p>
    </div>
  )
}
