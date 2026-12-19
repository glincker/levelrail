import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'

// Presentational: BuildersSection owns the dialog so it exists whatever the list state.
export function AddBuilderButton({
  variant = 'outline',
  onOpen,
}: Readonly<{ variant?: 'outline' | 'default'; onOpen: () => void }>) {
  const { t } = useTranslation('nodes')
  return (
    <Button size="sm" variant={variant} aria-haspopup="dialog" onClick={onOpen}>
      <PlusGlassIcon size="1.4em" />
      {t('builders.addButton')}
    </Button>
  )
}
