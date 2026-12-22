import { ZapGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'

export function AreaWhatIfButton({
  name,
  onClick,
}: {
  name: string
  onClick: () => void
}) {
  const t = useUntypedNamespaceT('canvas')
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon-sm"
      aria-label={t('zones.area.ask', { name })}
      title={t('zones.area.ask', { name })}
      onClick={onClick}
    >
      <ZapGlassIcon className="size-4" aria-hidden="true" />
    </Button>
  )
}

// ref: 238c6b1660fc
