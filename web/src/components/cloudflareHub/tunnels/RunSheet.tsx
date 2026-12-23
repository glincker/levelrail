import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CommandBlock } from '@/components/ui/code-block'
import { CopyButton } from '@/components/ui/copy-button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConnectorGuide } from '@/components/cloudflareTunnel/ConnectorGuide'
import { tokenFromRunCommand } from '@/components/cloudflareTunnel/connectorCommands'
import { RunHere } from './RunHere'
import type { TunnelRun } from '../../../queries/cloudflareTunnels'

// The token lives only in this component's props; closing drops it.
export function RunSheet({
  run,
  id,
  name,
  onClose,
}: Readonly<{
  run: TunnelRun
  id: string
  name: string
  onClose: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const [where, setWhere] = useState('here')
  const token = tokenFromRunCommand(run.docker)
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-xl">
        <SheetHeader>
          <SheetTitle>{t('tunnels.run.title', { name })}</SheetTitle>
          <SheetDescription>{t('tunnels.run.body')}</SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4">
          <p
            role="alert"
            className="rounded-lg bg-tone-warning-soft p-2 text-xs text-tone-warning"
          >
            {t('tunnels.run.shownOnce')}
          </p>
          <Tabs value={where} onValueChange={(v) => setWhere(String(v))}>
            <TabsList aria-label={t('tunnels.run.where')}>
              <TabsTrigger value="here">{t('tunnels.run.here')}</TabsTrigger>
              <TabsTrigger value="other">{t('tunnels.run.other')}</TabsTrigger>
            </TabsList>
            <TabsContent value="here">
              <div className="space-y-2">
                <RunHere tunnelId={id} />
                <p>{t('tunnels.run.hereBody')}</p>
                <CommandBlock code={run.levelrail} secret wrap />
                <p>{t('tunnels.run.hereSettings')}</p>
                <div className="flex flex-wrap items-center gap-3">
                  {token ? (
                    <CopyButton value={token}>
                      {t('tunnels.run.copyToken')}
                    </CopyButton>
                  ) : null}
                  <a
                    href="/settings/cloudflare-tunnel"
                    className="underline underline-offset-2"
                  >
                    {t('tunnels.run.openSettings')}
                  </a>
                </div>
              </div>
            </TabsContent>
            <TabsContent value="other">
              <ConnectorGuide token={token} />
            </TabsContent>
          </Tabs>
        </div>
        <SheetFooter className="flex-row justify-end">
          <Button type="button" onClick={onClose}>
            {t('tunnels.run.done')}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}

// ref: 03e8e963a627
