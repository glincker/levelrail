import { useState } from 'react'
import { useMutationState } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { DeviceLoginConfirmDialog } from '../attention/DeviceLoginConfirmDialog'
import { Button } from '@/components/ui/button'
import { CommandBlock } from '@/components/ui/code-block'
import { activeClient } from '../../lib/cliCommand'
import {
  deviceDecisionKey,
  type DeviceAuthRequest,
} from '../../queries/deviceAuth'

// The one request the CLI's link points at, so it is not just a tinted row in a long page.
export function CliApprovalCard({
  userCode,
  requests,
  apiUrl,
}: {
  userCode: string
  requests: DeviceAuthRequest[]
  apiUrl: string
}) {
  const { t } = useTranslation('attention')
  const [reviewing, setReviewing] = useState(false)
  const code = userCode.trim().toUpperCase().slice(0, 16)
  const request = requests.find((r) => r.user_code.toUpperCase() === code)
  const decisions = useMutationState({
    filters: { mutationKey: deviceDecisionKey, status: 'success' },
    select: (m) => ({
      code: String(m.state.variables).toUpperCase(),
      approved: m.options.mutationKey?.[1] === 'approve',
    }),
  })
  const decided = decisions.find((d) => d.code === code)

  let title = t('cliApproval.goneTitle')
  let body = t('cliApproval.goneBody', { code })
  if (decided) {
    title = decided.approved
      ? t('cliApproval.approvedTitle')
      : t('cliApproval.deniedTitle')
    body = decided.approved
      ? t('cliApproval.approvedBody')
      : t('cliApproval.deniedBody')
  } else if (request) {
    title = t('cliApproval.waitingTitle')
    body = t('cliApproval.waitingBody')
  }

  return (
    <section
      role="status"
      className="space-y-2 rounded-lg border border-border bg-muted/30 p-4"
    >
      <h2 className="text-sm font-semibold">{title}</h2>
      {request && !decided ? (
        <p className="font-mono text-3xl font-semibold tracking-widest">
          {request.user_code}
        </p>
      ) : null}
      <p className="text-sm text-muted-foreground">{body}</p>
      {request && !decided ? (
        <>
          {request.client_name ? (
            <p className="text-sm">{request.client_name}</p>
          ) : null}
          <Button type="button" size="sm" onClick={() => setReviewing(true)}>
            {t('cliApproval.review')}
          </Button>
          {reviewing ? (
            <DeviceLoginConfirmDialog
              request={request}
              open
              onOpenChange={setReviewing}
            />
          ) : null}
        </>
      ) : null}
      {!request && !decided ? (
        <CommandBlock code={`${activeClient()} login --api-url ${apiUrl}`} />
      ) : null}
    </section>
  )
}

// ref: 3daa6b3fed84
