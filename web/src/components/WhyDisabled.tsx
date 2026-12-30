import { useTranslation } from 'react-i18next'

export type DisabledReason =
  | 'name'
  | 'nameTaken'
  | 'nameInvalid'
  | 'url'
  | 'port'
  | 'env'
  | 'database'
  | 'values'
  | 'acknowledge'
  | 'loading'
  | 'recipients'

/** WhyDisabled states the first thing that still blocks a disabled submit. */
export function WhyDisabled({
  reasons,
}: Readonly<{ reasons: (DisabledReason | false | null | undefined)[] }>) {
  const { t } = useTranslation('common', { useSuspense: false })
  const reason = reasons.find((r) => Boolean(r))
  if (!reason) return null
  return (
    <p role="status" className="text-xs text-muted-foreground">
      {t(`whyDisabled.${reason}`)}
    </p>
  )
}

// ref: 375f1b88437b
