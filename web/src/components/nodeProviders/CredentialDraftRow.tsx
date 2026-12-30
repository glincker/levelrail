import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { DRAFT_MINUTES, type DraftChoice } from '@/lib/credentialDraft'

// Opt-in "keep what I typed" choice with a restored notice; the draft logic lives in the form hook.
export function CredentialDraftRow({
  choice,
  onChoice,
  restoredMinutes,
  onClear,
}: {
  choice: DraftChoice
  onChoice: (c: DraftChoice) => void
  restoredMinutes: number | null
  onClear: () => void
}) {
  const { t } = useTranslation('extensions')
  const secure = window.isSecureContext !== false
  const shown = !secure && typeof choice === 'number' ? 'tab' : choice
  const options: { id: DraftChoice; label: string }[] = [
    { id: 'off', label: t('cred.draft.off') },
    { id: 'tab', label: t('cred.draft.tab') },
    ...(secure ? DRAFT_MINUTES : []).map((m) => ({
      id: m,
      label:
        m >= 60 && m % 60 === 0
          ? t('cred.draft.hours', { n: m / 60 })
          : t('cred.draft.minutes', { n: m }),
    })),
  ]
  return (
    <section className="space-y-1.5">
      <div className="flex flex-wrap items-center gap-2">
        <span id="cred-draft-label" className="text-xs text-muted-foreground">
          {t('cred.draft.label')}
        </span>
        <div
          role="group"
          aria-labelledby="cred-draft-label"
          className="inline-flex flex-wrap gap-0.5 rounded-lg bg-foreground/6 p-0.5"
        >
          {options.map((o) => (
            <Button
              key={String(o.id)}
              type="button"
              size="sm"
              variant={o.id === shown ? 'default' : 'ghost'}
              aria-pressed={o.id === shown}
              className="max-sm:min-h-8"
              onClick={() => onChoice(o.id)}
            >
              {o.label}
            </Button>
          ))}
        </div>
      </div>
      {secure ? null : (
        <p className="text-xs text-muted-foreground">
          {t('cred.draft.httpsOnly')}
        </p>
      )}
      {typeof shown === 'number' ? (
        <p className="text-xs text-muted-foreground">
          {t('cred.draft.warning')}
        </p>
      ) : null}
      {restoredMinutes !== null ? (
        <p
          role="status"
          className="flex flex-wrap items-center gap-2 text-xs text-tone-success"
        >
          {t('cred.draft.restored', { n: restoredMinutes })}
          <Button type="button" size="sm" variant="ghost" onClick={onClear}>
            {t('cred.draft.clear')}
          </Button>
        </p>
      ) : choice !== 'off' ? (
        <Button type="button" size="sm" variant="ghost" onClick={onClear}>
          {t('cred.draft.clear')}
        </Button>
      ) : null}
    </section>
  )
}

// ref: 853b8c53bcc9
