import { useContext } from 'react'
import { useTranslation } from 'react-i18next'
import { TerminalGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'
import { BrandContext } from '../../lib/brandContext'
import { clientName } from '../../lib/cliCommand'
import {
  importPlanCommand,
  sessionPlatform,
  type WizardSource,
} from '../../lib/migrateSources'

/** CopyAgentPrompt copies a token-free brief an AI agent can run the migration from. */
export function CopyAgentPrompt({
  source,
  sourceUrl,
  sessionId,
}: {
  source: WizardSource
  sourceUrl?: string
  sessionId?: string
}) {
  const { t } = useTranslation('migration')
  const brand = useContext(BrandContext)
  const { copy } = useCopyToClipboard()
  if (!brand) return null
  const cli = clientName(brand)

  function onCopy() {
    const plan = importPlanCommand(cli, source, sourceUrl)
    const session = `${cli} import apps --session ${sessionId ?? 'SESSION_ID'}`
    const next = sessionId
      ? t('agentPrompt.resume', { receipt: `${session} --receipt` })
      : t('agentPrompt.start', {
          apply: plan.replace(/--plan$/, '--apply'),
        })
    copy(
      t('agentPrompt.text', {
        type: sessionPlatform(source),
        command: plan,
        next,
        verify: `${session} --verify`,
        rollback: `${session} --rollback`,
        tokenEnv: 'APP_IMPORT_SOURCE_TOKEN',
      }),
    )
    toast.add({ title: t('agentPrompt.copied'), type: 'success' })
  }

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button type="button" size="sm" variant="outline" onClick={onCopy}>
        <TerminalGlassIcon size="1.4em" aria-hidden="true" />
        {t('agentPrompt.button')}
      </Button>
      <p className="text-xs text-muted-foreground">{t('agentPrompt.hint')}</p>
    </div>
  )
}

// ref: b2d2b4e27c97
