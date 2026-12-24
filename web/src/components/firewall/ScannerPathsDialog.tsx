import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Textarea } from '@/components/ui/textarea'

/** ScannerPathsDialog edits the probe paths, one per line; the shipped list is stored as an empty one so it keeps updating. */
export function ScannerPathsDialog({
  onClose,
  paths,
  defaults,
  max,
  pending,
  onSave,
}: {
  onClose: () => void
  paths: string[]
  defaults: string[]
  max: number
  pending: boolean
  onSave: (paths: string[]) => void
}) {
  const { t } = useTranslation('firewall')
  const shipped = defaults.join('\n')
  const [text, setText] = useState(
    paths.length > 0 ? paths.join('\n') : shipped,
  )
  const parsed = text
    .split('\n')
    .map((l) => l.trim())
    .filter((l) => l !== '')
  const invalid =
    parsed.length > max ||
    parsed.some((p) => !p.startsWith('/') || p.length < 4 || p.length > 128)

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      title={t('scanners.pathsTitle')}
      subtitle={t('scanners.pathsHelp')}
      focusBody
    >
      <div className="grid gap-4">
        <Textarea
          aria-label={t('scanners.pathsTitle')}
          aria-invalid={invalid ? true : undefined}
          rows={12}
          className="font-mono text-xs"
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
        {invalid ? (
          <p role="alert" className="text-xs text-destructive">
            {t('scanners.pathsInvalid', { max })}
          </p>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="ghost"
            onClick={() => setText(shipped)}
          >
            {t('bots.listReset')}
          </Button>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button
            type="button"
            disabled={pending || invalid}
            onClick={() => onSave(parsed.join('\n') === shipped ? [] : parsed)}
          >
            {t('save')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
