import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { RoleGate } from '@/components/ui/RoleGate'
import { toast } from '@/components/ui/toast'
import { useExpireSilence, useSilences } from '../queries/alertNoise'
import { formatDate } from './alertRulesFormat'

// Offers to end only a silence aimed at this one rule: ending a wider one, or a
// maintenance window, would unmute things the reader cannot see from here.
export function RuleSilenceEnd({
  ruleId,
  ruleName,
  silenceId,
}: {
  ruleId: string
  ruleName: string
  silenceId: string
}) {
  const { t } = useTranslation('alertSetup')
  const silences = useSilences(false)
  const expire = useExpireSilence()
  const silence = silences.data?.find((s) => s.id === silenceId)
  if (!silence) return null
  const ids = silence.matchers.rule_ids
  const onlyThisRule =
    !silence.broad &&
    (silence.source ?? 'manual') === 'manual' &&
    silence.can_change !== false &&
    ids?.length === 1 &&
    ids[0] === ruleId

  return (
    <span className="flex flex-col items-start gap-1">
      <span className="text-xs text-muted-foreground">
        {t('rules.silencedUntil', { date: formatDate(silence.ends_at, '-') })}
      </span>
      {onlyThisRule ? (
        <RoleGate ability="write">
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="min-h-11 sm:min-h-0"
            disabled={expire.isPending}
            aria-label={t('rules.endSilenceAria', { name: ruleName })}
            onClick={() => {
              expire.mutate(silence.id, {
                onSuccess: () => {
                  toast.add({
                    title: t('rules.silenceEnded', { name: ruleName }),
                    type: 'success',
                  })
                },
                onError: (err) => {
                  toast.add({ title: err.message, type: 'error' })
                },
              })
            }}
          >
            {t('rules.endSilence')}
          </Button>
        </RoleGate>
      ) : null}
    </span>
  )
}

// ref: d55fc46a9dac
