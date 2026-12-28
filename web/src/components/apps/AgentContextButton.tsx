import { useTranslation } from 'react-i18next'
import { CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useCopyAgentContext } from '@/hooks/useCopyAgentContext'

/** Copies the secret free summary a coding agent needs to work on this app. */
export function AgentContextButton({ appName }: { appName: string }) {
  const { t } = useTranslation('appOverview')
  const { copy, pending } = useCopyAgentContext(appName)
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      disabled={pending}
      onClick={copy}
    >
      <CopyGlassIcon size="1.4em" aria-hidden="true" />
      {t('agentContext.copy')}
    </Button>
  )
}

// ref: b780b092ce91
