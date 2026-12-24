import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CodeBlock, CommandBlock } from '@/components/ui/code-block'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { detectVisitorOS } from '@/lib/clientPlatform'
import { useCloudflareTunnelStatus } from '@/queries/cloudflareTunnel'
import {
  defaultPlatform,
  INSTALL_COMMANDS,
  PLATFORMS,
  runCommand,
  VERIFY_COMMANDS,
  WINDOWS_MSI,
  type ConnectorPlatform,
} from './connectorCommands'

const PLACEHOLDER = '<TOKEN>'

/** Install, run and verify steps for a connector on another machine. */
export function ConnectorGuide({
  token,
  dsm,
}: Readonly<{ token?: string; dsm?: boolean }>) {
  const { t } = useTranslation('cloudflareTunnel')
  const settings = useCloudflareTunnelStatus(dsm === undefined).data
  const [picked, setPicked] = useState<ConnectorPlatform | null>(null)
  const system =
    picked ?? defaultPlatform(dsm ?? settings?.dsm, detectVisitorOS())
  const install = INSTALL_COMMANDS[system]
  const prompt = system !== 'windows'
  return (
    <div className="space-y-2">
      <p className="text-sm text-foreground">{t('guide.pick')}</p>
      <Tabs
        value={system}
        onValueChange={(v) => setPicked(v as ConnectorPlatform)}
      >
        <TabsList
          aria-label={t('guide.systems')}
          className="h-auto flex-wrap justify-start"
        >
          {PLATFORMS.map((s) => (
            <TabsTrigger key={s} value={s}>
              {t(`guide.system.${s}`)}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value={system}>
          <ol className="list-decimal space-y-3 pl-5">
            <li className="space-y-1">
              <p>{t(`guide.install.${system}`)}</p>
              {install ? (
                <CodeBlock code={install} language="bash" wrap />
              ) : null}
              {system === 'windows' ? (
                <a
                  href={WINDOWS_MSI}
                  target="_blank"
                  rel="noreferrer"
                  className="underline underline-offset-2"
                >
                  {t('guide.download')}
                </a>
              ) : null}
            </li>
            <li className="space-y-1">
              <p>{t(`guide.run.${system}`)}</p>
              <CommandBlock
                code={runCommand(system, token ?? PLACEHOLDER)}
                secret={token !== undefined}
                prompt={prompt}
                wrap
              />
            </li>
            <li className="space-y-1">
              <p>{t('guide.verify')}</p>
              <CommandBlock
                code={VERIFY_COMMANDS[system]}
                prompt={prompt}
                wrap
              />
            </li>
          </ol>
        </TabsContent>
      </Tabs>
    </div>
  )
}
