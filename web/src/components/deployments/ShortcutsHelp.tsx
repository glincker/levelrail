import * as React from 'react'
import { useTranslation } from 'react-i18next'
import { KeyboardGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ShortcutsSheet } from '@/components/shell/ShortcutsSheet'

export interface ShortcutsHelpProps {
  open?: boolean
  onOpenChange?: (open: boolean) => void
}

// With open set it is menu-driven; otherwise a button opens the shared sheet.
export function ShortcutsHelp({ open, onOpenChange }: ShortcutsHelpProps) {
  const { t } = useTranslation('deploys')
  const [own, setOwn] = React.useState(false)
  if (open !== undefined) {
    return <ShortcutsSheet open={open} onOpenChange={onOpenChange ?? noop} />
  }
  return (
    <>
      <Button
        variant="ghost"
        size="sm"
        className="hidden md:inline-flex"
        onClick={() => {
          setOwn(true)
        }}
      >
        <KeyboardGlassIcon size="1.4em" aria-hidden="true" />
        {t('deployList.shortcuts')}
      </Button>
      <ShortcutsSheet open={own} onOpenChange={setOwn} />
    </>
  )
}

function noop() {}
