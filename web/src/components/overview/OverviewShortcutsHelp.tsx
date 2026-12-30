import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { KeyboardGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { DialogTitle } from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import { Kbd } from '@/components/kit'
import { OVERVIEW_SHORTCUTS } from './useOverviewHotkeys'

/** Button listing the app page's own keys; hidden on touch-sized screens. */
export function OverviewShortcutsHelp() {
  const { t } = useTranslation('palette')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        className="hidden self-start md:inline-flex"
        onClick={() => {
          setOpen(true)
        }}
      >
        <KeyboardGlassIcon size="1.4em" aria-hidden="true" />
        {t('keyboardShortcuts')}
      </Button>
      <ModalShell open={open} onOpenChange={setOpen} size="sm" focusBody>
        <div className="grid gap-4">
          <ModalHeader>
            <DialogTitle>{t('keyboardShortcuts')}</DialogTitle>
          </ModalHeader>
          <ul className="grid gap-1.5">
            {OVERVIEW_SHORTCUTS.map((s) => (
              <li
                key={s.key}
                className="flex items-center justify-between gap-3 text-sm"
              >
                <span>{t(`shortcutsSheet.${s.labelKey}`)}</span>
                <Kbd keys={[...s.keys]} />
              </li>
            ))}
          </ul>
        </div>
      </ModalShell>
    </>
  )
}

// ref: 0399234bf107
