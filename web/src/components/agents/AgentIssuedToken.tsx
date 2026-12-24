import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { CommandBlock } from '@/components/ui/code-block'
import { ModalFooter } from '@/components/ui/modal-shell'
import { agentConnectCommand, agentEnvCommand } from '../../lib/agentNextStep'
import type { AgentTokenIssued } from '../../queries/agentIdentities'

// Shows a freshly issued agent token. Closing the dialog discards it.
export function AgentIssuedToken({
  issued,
  cli,
  apiURL,
  onDone,
}: Readonly<{
  issued: AgentTokenIssued
  cli: string
  apiURL: string
  onDone: () => void
}>) {
  const { t } = useTranslation('agentIdentities')
  return (
    <div className="min-w-0 space-y-3">
      <Alert variant="warning">
        <AlertDescription>{t('issued.once')}</AlertDescription>
      </Alert>
      <CommandBlock
        secret
        wrap
        prompt={false}
        code={issued.token}
        label={t('issued.tokenLabel')}
      />
      <p className="text-sm font-medium">{t('issued.envStep')}</p>
      <CommandBlock
        secret
        wrap
        prompt={false}
        code={agentEnvCommand(issued.token, apiURL)}
        label={t('issued.envLabel')}
      />
      <p className="text-sm font-medium">{t('issued.connectStep')}</p>
      <CommandBlock
        wrap
        code={agentConnectCommand(cli, issued.agent.client_kind)}
        label={t('issued.connectLabel')}
      />
      <p className="text-xs text-muted-foreground">{t('issued.safety')}</p>
      <ModalFooter>
        <Button type="button" onClick={onDone}>
          {t('issued.done')}
        </Button>
      </ModalFooter>
    </div>
  )
}

// ref: 179ca358ff7e
