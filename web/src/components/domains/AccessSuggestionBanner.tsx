import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon, SparklesGlassIcon } from '@thesvg/ui-react'
import { Card } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ApiError } from '../../lib/apiError'
import { useIsRoot } from '../../hooks/useIsRoot'
import { noteKey, whyKey } from '../../lib/accessSetup'
import {
  useAccessSetup,
  useApplyAccessSetup,
  useUpdateAccessSetup,
  type AccessApply,
  type AccessField,
} from '../../queries/accessSetup'

// Confirms exactly the values shown, so the server applies what was reviewed.
export function ApplyAccessDialog({
  changes,
  suggestionId,
  onClose,
}: {
  changes: { field: AccessField; to: string }[] | null
  suggestionId?: string
  onClose: () => void
}) {
  const { t } = useTranslation('accessSetup')
  const apply = useApplyAccessSetup()
  const [sentId, setSentId] = useState<string>()
  // A 409 refetches, so the dialog now lists the new values to review.
  const moved =
    apply.error instanceof ApiError &&
    apply.error.status === 409 &&
    sentId !== undefined &&
    sentId !== suggestionId
  const close = () => {
    apply.reset()
    setSentId(undefined)
    onClose()
  }
  return (
    <ConfirmDialog
      open={changes !== null}
      onOpenChange={(open) => {
        if (!open) close()
      }}
      title={t('apply.title')}
      description={t('apply.description')}
      consequences={(changes ?? []).map(
        (c) => `${String(t(`field.${c.field}`))}: ${c.to}`,
      )}
      confirmLabel={t('apply.confirm')}
      pendingLabel={t('apply.pending')}
      pending={apply.isPending}
      error={moved ? t('apply.changed') : apply.error?.message}
      onConfirm={() => {
        const body: AccessApply = {}
        if (suggestionId) {
          body.suggestion_id = suggestionId
          setSentId(suggestionId)
        } else {
          for (const c of changes ?? []) body[c.field] = c.to
        }
        apply.mutate(body, { onSuccess: close })
      }}
    />
  )
}

export function AccessSuggestionBanner() {
  const { t } = useTranslation('accessSetup')
  const isRoot = useIsRoot()
  const { data } = useAccessSetup()
  const dismiss = useUpdateAccessSetup()
  const [confirming, setConfirming] = useState(false)
  const suggestion = data?.suggestion
  if (!suggestion || suggestion.dismissed) return null
  const { changes, notes } = suggestion
  if (changes.length === 0 && notes.length === 0) return null

  const reason = (why: string) => {
    const k = whyKey(why)
    if (!k) return why
    return k.key === 'appsShare'
      ? t('why.appsShare', { count: k.count })
      : t(`why.${k.key}`)
  }

  return (
    <Card
      role="region"
      aria-labelledby="access-suggestion-title"
      size="sm"
      className="gap-2 border-l-2 border-state-accent px-(--card-spacing)"
    >
      <div className="flex flex-wrap items-center gap-2">
        <SparklesGlassIcon className="size-5 shrink-0" aria-hidden="true" />
        <h2 id="access-suggestion-title" className="text-sm font-semibold">
          {changes.length > 0 ? t('suggestion.title') : t('suggestion.noted')}
        </h2>
        {changes.length > 0 ? (
          <div className="flex flex-wrap items-center gap-2 sm:ml-auto">
            {isRoot ? (
              <>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  disabled={dismiss.isPending}
                  onClick={() => {
                    dismiss.mutate({ dismiss_suggestion: true })
                  }}
                >
                  {t('suggestion.dismiss')}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  onClick={() => {
                    setConfirming(true)
                  }}
                >
                  {t('suggestion.apply')}
                </Button>
              </>
            ) : (
              <span className="text-xs text-muted-foreground">
                {t('readOnly')}
              </span>
            )}
          </div>
        ) : null}
      </div>
      {changes.length > 0 ? (
        <ul className="space-y-1.5">
          {changes.map((c) => (
            <li
              key={c.field}
              className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5 text-sm"
            >
              <span className="font-medium">{t(`field.${c.field}`)}</span>
              <span className="font-mono text-xs break-all text-muted-foreground">
                {c.from || t('suggestion.unset')}
              </span>
              <span aria-hidden="true">{'->'}</span>
              <span className="sr-only">{t('suggestion.to')}</span>
              <span className="font-mono text-xs break-all">{c.to}</span>
              <span className="basis-full text-xs text-muted-foreground">
                {reason(c.why)}
              </span>
            </li>
          ))}
        </ul>
      ) : null}
      {notes.map((n) => {
        const k = noteKey(n)
        return (
          <p key={n} className="flex items-start gap-1.5 text-xs">
            <CircleAlertGlassIcon
              className="size-4.5 shrink-0 text-tone-warning"
              aria-hidden="true"
            />
            {k ? t(`note.${k}`) : n}
          </p>
        )
      })}
      {dismiss.error ? (
        <p role="alert" className="text-xs text-destructive">
          {dismiss.error.message}
        </p>
      ) : null}
      <ApplyAccessDialog
        changes={confirming ? changes : null}
        suggestionId={suggestion.id}
        onClose={() => {
          setConfirming(false)
        }}
      />
    </Card>
  )
}

// ref: 0f7df80e9c2c
