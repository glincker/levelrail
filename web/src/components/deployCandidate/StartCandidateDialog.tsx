import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalShell } from '@/components/ui/modal-shell'
import { useStartCandidate } from '../../queries/deployCandidate'

/** Asks which version to try and says what the copy shares with the live app. */
export function StartCandidateDialog({
  appName,
  listedOn,
  canBuild,
  isStatic,
  hasHelpers,
  notes,
  onClose,
}: {
  appName: string
  /** The app whose page shows the card. */
  listedOn: string
  /** False when the app has no source to build, so only an image can be tried. */
  canBuild: boolean
  /** A static site is only built from Git, so there is no image to name. */
  isStatic: boolean
  /** True when the app has init containers or sidecars, which the copy leaves out unless asked. */
  hasHelpers: boolean
  notes: string[]
  onClose: () => void
}) {
  const { t } = useTranslation('deployCandidate')
  const id = useId()
  const start = useStartCandidate(appName, listedOn)
  const [from, setFrom] = useState<'ref' | 'image'>(canBuild ? 'ref' : 'image')
  const [value, setValue] = useState('')
  const [withHelpers, setWithHelpers] = useState(false)
  const trimmed = value.trim()
  const formId = `${id}-form`

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      focusBody
      title={t('startTitle', { name: appName })}
      subtitle={t('hint')}
      footer={
        <>
          <Button variant="outline" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button
            type="submit"
            form={formId}
            disabled={start.isPending || (from === 'image' && trimmed === '')}
          >
            {start.isPending ? t('starting') : t('start')}
          </Button>
        </>
      }
    >
      <form
        id={formId}
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          start.mutate(
            {
              ...(trimmed ? { [from]: trimmed } : {}),
              ...(withHelpers ? { with_init_and_sidecars: true } : {}),
            },
            { onSuccess: onClose },
          )
        }}
      >
        {canBuild && !isStatic ? (
          <div
            role="group"
            aria-label={t('source')}
            className="flex flex-wrap gap-2"
          >
            {(['ref', 'image'] as const).map((kind) => (
              <Button
                key={kind}
                type="button"
                size="sm"
                variant={from === kind ? 'secondary' : 'ghost'}
                aria-pressed={from === kind}
                onClick={() => {
                  setFrom(kind)
                  setValue('')
                }}
              >
                {t(`from.${kind}`)}
              </Button>
            ))}
          </div>
        ) : null}
        <div className="space-y-1.5">
          <Label htmlFor={id}>{t(`label.${from}`)}</Label>
          <Input
            id={id}
            value={value}
            autoComplete="off"
            spellCheck={false}
            placeholder={from === 'ref' ? 'main' : 'ghcr.io/acme/web:1.8'}
            aria-describedby={from === 'ref' ? `${id}-hint` : undefined}
            onChange={(e) => {
              setValue(e.target.value)
            }}
          />
          {from === 'ref' ? (
            <p id={`${id}-hint`} className="text-xs text-muted-foreground">
              {t('refHint')}
            </p>
          ) : null}
        </div>
        {hasHelpers ? (
          <div className="flex items-start gap-2">
            <Checkbox
              id={`${id}-helpers`}
              checked={withHelpers}
              aria-describedby={`${id}-helpers-hint`}
              onCheckedChange={(checked) => {
                setWithHelpers(checked)
              }}
            />
            <div className="space-y-1">
              <Label htmlFor={`${id}-helpers`}>{t('helpers')}</Label>
              <p
                id={`${id}-helpers-hint`}
                className="text-xs text-pretty text-muted-foreground"
              >
                {t('helpersHint')}
              </p>
            </div>
          </div>
        ) : null}
        <ul className="list-disc space-y-1 pl-4 text-xs text-pretty text-muted-foreground">
          {notes.map((note) => (
            <li key={note}>{note}</li>
          ))}
        </ul>
        {start.error ? (
          <Alert variant="destructive">
            <AlertDescription>{start.error.message}</AlertDescription>
          </Alert>
        ) : null}
      </form>
    </ModalShell>
  )
}
