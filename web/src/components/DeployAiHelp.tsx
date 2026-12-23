import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { BotGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { setAiChatSeed } from '../lib/aiChatSeed'
import { devModeQueryOptions } from '../queries/devMode'
import { diagnosisQueryOptions } from '../queries/diagnosis'
import type { DeployFailure } from '../types/deployFailure'

/** DeployAiHelp hands a failed deploy to an outside agent or the built-in assistant. */
export function DeployAiHelp({
  appName,
  deployId,
  failure,
  className = 'mt-2 flex flex-wrap items-center gap-2',
}: {
  appName: string
  deployId: string
  failure?: DeployFailure
  className?: string
}) {
  const { t } = useTranslation('gitBuild')
  const queryClient = useQueryClient()
  const { data: mode } = useQuery(devModeQueryOptions())
  const [copying, setCopying] = useState(false)

  const copy = async () => {
    setCopying(true)
    try {
      const { buildDiagnosisBundle } = await import('../lib/diagnosisBundle')
      // The recorded failure is still worth copying when diagnose is unreachable.
      const diagnosis = await queryClient
        .fetchQuery(diagnosisQueryOptions(appName, deployId))
        .catch(() => undefined)
      await copyText(
        buildDiagnosisBundle({ appName, deployId, failure, diagnosis }),
        undefined,
        { title: t('aiHelp.copied') },
      )
    } catch {
      toast.add({ title: t('aiHelp.copyFailed'), type: 'error' })
    } finally {
      setCopying(false)
    }
  }

  return (
    <div className={className}>
      <Button
        type="button"
        variant="outline"
        size="xs"
        disabled={copying}
        onClick={() => void copy()}
      >
        <CopyGlassIcon size="1.4em" aria-hidden="true" />
        {t('aiHelp.copy')}
      </Button>
      {mode?.experimental.includes('ai-chat') ? (
        <Link
          to="/ai-assistant"
          className={buttonVariants({ size: 'xs', variant: 'outline' })}
          onClick={() => {
            setAiChatSeed(t('aiHelp.seed', { app: appName, deploy: deployId }))
          }}
        >
          <BotGlassIcon size="1.4em" aria-hidden="true" />
          {t('aiHelp.ask')}
        </Link>
      ) : null}
    </div>
  )
}

// ref: f9ed4b5de45c
