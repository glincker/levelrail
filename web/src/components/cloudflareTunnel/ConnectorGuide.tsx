import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CodeBlock, CommandBlock } from '@/components/ui/code-block'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { detectVisitorOS } from '@/lib/clientPlatform'

const SYSTEMS = ['linux', 'macos', 'windows', 'docker'] as const
type System = (typeof SYSTEMS)[number]

const PLACEHOLDER = '<TOKEN>'
const WINDOWS_MSI =
  'https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-windows-amd64.msi'
const LINUX_INSTALL = `sudo mkdir -p --mode=0755 /usr/share/keyrings
curl -fsSL https://pkg.cloudflare.com/cloudflare-main.gpg | sudo tee /usr/share/keyrings/cloudflare-main.gpg >/dev/null
echo 'deb [signed-by=/usr/share/keyrings/cloudflare-main.gpg] https://pkg.cloudflare.com/cloudflared any main' | sudo tee /etc/apt/sources.list.d/cloudflared.list
sudo apt-get update && sudo apt-get install cloudflared`

const VERIFY: Record<System, string> = {
  linux: 'sudo systemctl status cloudflared',
  macos: 'sudo launchctl list | grep cloudflared',
  windows: 'Get-Service cloudflared',
  docker: 'docker logs cloudflared',
}

function runCommand(system: System, token: string): string {
  if (system === 'windows') return `cloudflared.exe service install ${token}`
  if (system === 'docker') {
    return `docker run -d --name cloudflared --restart unless-stopped cloudflare/cloudflared:latest tunnel --no-autoupdate run --token ${token}`
  }
  return `sudo cloudflared service install ${token}`
}

function visitorSystem(): System {
  const os = detectVisitorOS()
  if (os === 'mac') return 'macos'
  return os === 'windows' ? 'windows' : 'linux'
}

/** Install, run and verify steps for a connector on another machine. */
export function ConnectorGuide({ token }: Readonly<{ token?: string }>) {
  const { t } = useTranslation('cloudflareTunnel')
  const [system, setSystem] = useState<System>(visitorSystem)
  return (
    <div className="space-y-2">
      <p className="text-xs text-muted-foreground">{t('guide.pick')}</p>
      <Tabs value={system} onValueChange={(v) => setSystem(v as System)}>
        <TabsList aria-label={t('guide.systems')}>
          {SYSTEMS.map((s) => (
            <TabsTrigger key={s} value={s}>
              {t(`guide.system.${s}`)}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value={system}>
          <ol className="list-decimal space-y-3 pl-5">
            <li className="space-y-1">
              <p>{t(`guide.install.${system}`)}</p>
              {system === 'linux' ? (
                <CodeBlock code={LINUX_INSTALL} language="bash" wrap />
              ) : null}
              {system === 'macos' ? (
                <CommandBlock code="brew install cloudflared" wrap />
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
                prompt={system !== 'windows'}
                wrap
              />
            </li>
            <li className="space-y-1">
              <p>{t('guide.verify')}</p>
              <CommandBlock
                code={VERIFY[system]}
                prompt={system !== 'windows'}
                wrap
              />
            </li>
          </ol>
        </TabsContent>
      </Tabs>
    </div>
  )
}
