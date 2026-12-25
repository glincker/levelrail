import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { formatDateTime } from '../lib/formatDate'
import { deployAttemptsQueryOptions } from '../queries/deployAttempts'
import { CancelDeployDialog } from './CancelDeployDialog'

// The deploy that waits for this app's offline server. History is loaded only while the server is
// offline or a known deploy still waits, because the overview has a request budget.
export function WaitingDeployBanner({
  appName,
  nodeOffline,
}: {
  appName: string
  nodeOffline: boolean
}) {
  const { t } = useTranslation('nodes')
  const [cancelOpen, setCancelOpen] = useState(false)
  const attempts = useQuery({
    ...deployAttemptsQueryOptions(appName),
    enabled: (query) =>
      nodeOffline ||
      (query.state.data?.some((a) => a.waiting_for_node) ?? false),
  })
  const waiting = attempts.data?.find((a) => a.waiting_for_node)
  if (!waiting?.waiting_for_node) return null
  return (
    <>
      <Banner
        variant="warning"
        title={t('waitingDeploy.title', {
          node: waiting.waiting_for_node.node,
        })}
        action={
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              setCancelOpen(true)
            }}
          >
            {t('waitingDeploy.cancel')}
          </Button>
        }
      >
        <p>
          {t('waitingDeploy.body', {
            until: formatDateTime(waiting.waiting_for_node.expires_at),
          })}
        </p>
      </Banner>
      <CancelDeployDialog
        appName={appName}
        deployId={waiting.id}
        running={false}
        open={cancelOpen}
        onOpenChange={setCancelOpen}
      />
    </>
  )
}

// ref: ef010ed6c090
