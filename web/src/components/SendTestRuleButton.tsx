import { SendGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useTestAlertRule } from '../queries/alertNoise'

// Sends one immediate test message through the rule's channel and reports how it ended.
export function SendTestRuleButton({
  appName,
  ruleId,
  ruleName,
}: {
  appName: string
  ruleId: string
  ruleName: string
}) {
  const ta = useUntypedNamespaceT('alertSetup')
  const test = useTestAlertRule(appName)

  function run() {
    test.mutate(ruleId, {
      onSuccess: (res) => {
        if (res.outcome === 'delivered') {
          toast.add({
            title: ta('rules.testDelivered', { name: ruleName }),
            type: 'success',
          })
        } else if (res.outcome === 'no_channel') {
          toast.add({
            title: ta('rules.testNoChannel', { name: ruleName }),
            type: 'error',
          })
        } else {
          toast.add({
            title: ta('rules.testFailed', { reason: res.reason ?? '' }),
            type: 'error',
          })
        }
      },
      onError: (err) => {
        toast.add({ title: err.message, type: 'error' })
      },
    })
  }

  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      disabled={test.isPending}
      aria-label={ta('rules.sendTestAria', { name: ruleName })}
      onClick={run}
    >
      <SendGlassIcon className="size-5" aria-hidden="true" />
      {ta('rules.sendTest')}
    </Button>
  )
}

// ref: 8d54ecb8f1e1
