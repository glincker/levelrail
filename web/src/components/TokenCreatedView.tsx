import { useTranslation } from 'react-i18next'
import { Alert } from '@/components/ui/alert'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { CodeBlock, CommandBlock } from '@/components/ui/code-block'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ModalFooter } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { CreateFlowHeader, CreateFlowSteps } from './CreateFlowKit'
import { ServerAddressNote } from './ServerAddressNote'
import { TOKEN_STEPS } from './tokenCreateSteps'
import type { CreateTokenResponse } from '../types/token'
import { useServerBase } from '../lib/serverAddress'
import { ciDeploySnippet, listAppsSnippets } from '../lib/apiSnippets'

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
  const snippets = listAppsSnippets(base)
  const ciDeploy = ciDeploySnippet(base, created.abilities)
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
      <Tabs defaultValue="curl">
        <TabsList aria-label={t('tokenCreated.tryIt')}>
          {snippets.map((s) => (
            <TabsTrigger key={s.id} value={s.id}>
              {s.label}
            </TabsTrigger>
          ))}
          {ciDeploy && (
            <TabsTrigger value="ci">{t('tokenCreated.ciTab')}</TabsTrigger>
          )}
        </TabsList>
        {snippets.map((s) => (
          <TabsContent key={s.id} value={s.id}>
            <CodeBlock code={s.code} language={s.language} wrap />
          </TabsContent>
        ))}
        {ciDeploy && (
          <TabsContent value="ci" className="space-y-2">
            <p className="text-sm text-muted-foreground">
              {t('tokenCreated.ciNote')}
            </p>
            <CodeBlock code={ciDeploy} language="shell" wrap />
          </TabsContent>
        )}
      </Tabs>
      <ServerAddressNote />
      <ModalFooter>
        <Button type="button" onClick={onDone}>
          {t('tokenCreated.done')}
        </Button>
      </ModalFooter>
    </>
  )
}
