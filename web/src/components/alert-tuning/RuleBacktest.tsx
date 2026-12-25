import { useTranslation } from 'react-i18next'
import { useDebouncedValue } from '@/hooks/useDebouncedValue'
import { parseGoDuration } from '@/lib/goDuration'
import { useBacktest } from '@/queries/alertTuning'

const TYPING_MS = 500

/** RuleBacktest says how often a saved rule would have fired with the limit being typed. */
export default function RuleBacktest({
  appName,
  ruleId,
  threshold,
  forDuration,
}: {
  appName: string
  ruleId: string
  threshold: string | number | undefined
  forDuration: string | undefined
}) {
  const { t } = useTranslation('alertTuning')
  const text = useDebouncedValue(String(threshold ?? '').trim(), TYPING_MS)
  const wait = useDebouncedValue((forDuration ?? '').trim(), TYPING_MS)
  const value = Number(text)
  const valid =
    text !== '' &&
    Number.isFinite(value) &&
    (wait === '' || parseGoDuration(wait) !== null)
  const test = useBacktest(
    appName,
    ruleId,
    valid ? { threshold: value, for_duration: wait } : null,
  )
  if (!valid) return null
  let line = t('rule.testing')
  if (test.error) line = test.error.message
  else if (test.data?.candidate)
    line = t(test.data.at_least ? 'rule.wouldAtLeast' : 'rule.would', {
      days: test.data.days,
      total: test.data.candidate.count,
    })
  else if (test.data) line = t('rule.cannotTest')
  return (
    <p role="status" className="text-xs text-muted-foreground">
      {line}
    </p>
  )
}

// ref: effc4474ba5f
