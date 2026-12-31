import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CommandBlock } from '@/components/ui/code-block'
import { CliInstallPicker } from './CliInstallPicker'
import { defaultInstallOS } from './cliPlatform'

const CLIENT = 'claude-code'

export function AgentCliSteps({
  cli,
  serverUrl,
  withSetup = false,
}: Readonly<{
  cli: string
  serverUrl: string
  /** Adds install and personal sign-in, for screens that do not already show them. */
  withSetup?: boolean
}>) {
  const { t } = useTranslation('agentWay', { useSuspense: false })
  const [os, setOS] = useState(defaultInstallOS)
  return (
    <div className="min-w-0 space-y-2">
      {withSetup ? (
        <>
          <CliInstallPicker selected={os} onSelect={setOS} />
          <p className="text-xs text-muted-foreground">{t('steps.login')}</p>
          <CommandBlock
            code={`${cli} auth login ${serverUrl}`}
            label={t('steps.loginLabel')}
          />
        </>
      ) : null}
      <p className="text-xs text-muted-foreground">{t('steps.agent')}</p>
      <CommandBlock
        code={`${cli} agents login --name coding-agent --client ${CLIENT} --ability read --api-url ${serverUrl}`}
        label={t('steps.agentLabel')}
      />
      <p className="text-xs text-muted-foreground">{t('steps.skills')}</p>
      <CommandBlock
        code={`${cli} agents skills install ${CLIENT}`}
        label={t('steps.skillsLabel')}
      />
    </div>
  )
}

// ref: a2fb961f77eb
