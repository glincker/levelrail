import { useTranslation } from 'react-i18next'
import { Alert } from '@/components/ui/alert'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { CommandBlock } from '@/components/ui/code-block'
import { ModalFooter } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { CreateFlowHeader, CreateFlowSteps } from './CreateFlowKit'
import { ServerAddressNote } from './ServerAddressNote'
import { TOKEN_STEPS } from './tokenCreateSteps'
import type { CreateTokenResponse } from '../types/token'
import { useServerBase } from '../lib/serverAddress'

// Shows a freshly minted token exactly once. The plaintext is never cached
// (the create mutation invalidates the list instead of storing the
// response), so closing the surrounding dialog is what discards it.
export function TokenCreatedView({
  created,
  onDone,
}: {
  created: CreateTokenResponse
  onDone: () => void
}) {
  const { t } = useTranslation('access')
  const { base } = useServerBase()
  // The header reads an env variable, so the secret stays out of shell history.
  const curl = `curl -H "Authorization: Bearer $LEVELRAIL_TOKEN" ${base}/api/v1/apps`
  return (
    <>
      <CreateFlowHeader
        title={t('tokenCreated.title')}
        description={t('tokenCreated.ready', { name: created.name })}
      />
      <CreateFlowSteps steps={TOKEN_STEPS} currentIndex={1} />
      <Alert variant="warning" className="flex items-start gap-2">
        <TriangleAlertGlassIcon className="mt-0.5 size-6 shrink-0 text-tone-warning" />
        <p className="text-sm">{t('tokenCreated.copyNow')}</p>
      </Alert>
      <CommandBlock code={created.token} prompt={false} wrap />
      <p className="text-sm text-muted-foreground">{t('tokenCreated.tryIt')}</p>
      <CommandBlock code={curl} prompt={false} wrap />
      <ServerAddressNote />
      <ModalFooter>
        <Button type="button" onClick={onDone}>
          {t('tokenCreated.done')}
        </Button>
      </ModalFooter>
    </>
  )
}
