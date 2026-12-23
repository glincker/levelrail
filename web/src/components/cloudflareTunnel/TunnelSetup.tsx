import type { FormEvent, ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { InfoTip } from '@/components/kit'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { TUNNELS_URL } from './connectorCommands'

function Step({
  n,
  title,
  info,
  children,
}: Readonly<{
  n: number
  title: ReactNode
  info: string
  children: ReactNode
}>) {
  return (
    <li className="flex min-w-0 gap-3 rounded-xl bg-muted/50 p-4">
      <span
        aria-hidden="true"
        className="flex size-7 shrink-0 items-center justify-center rounded-full bg-card text-sm font-semibold text-foreground ring-1 ring-border"
      >
        {n}
      </span>
      <div className="min-w-0 flex-1 space-y-3">
        <div className="flex min-h-7 items-center gap-1.5 text-base font-medium text-foreground">
          {title}
          <InfoTip compact>{info}</InfoTip>
        </div>
        {children}
      </div>
    </li>
  )
}

/** First run: create the tunnel in Cloudflare, then paste its token here. */
export function TunnelSetup({
  token,
  pending,
  saving,
  onToken,
  onSubmit,
}: Readonly<{
  token: string
  pending: boolean
  saving: boolean
  onToken: (value: string) => void
  onSubmit: (e: FormEvent) => void
}>) {
  const { t } = useTranslation('cloudflareTunnel')
  return (
    <div className="@container">
      <ol className="grid gap-3 @2xl:grid-cols-[2fr_3fr]">
        <Step n={1} title={t('setup.create')} info={t('steps.create')}>
          <Button
            variant="outline"
            nativeButton={false}
            render={<a href={TUNNELS_URL} target="_blank" rel="noreferrer" />}
          >
            {t('steps.openCloudflare')}
            <ExternalLinkGlassIcon size="1.4em" aria-hidden="true" />
          </Button>
        </Step>
        <Step
          n={2}
          title={
            <Label htmlFor="cloudflare-tunnel-token" className="text-base">
              {t('form.tokenLabel')}
            </Label>
          }
          info={t('steps.copy')}
        >
          <form onSubmit={onSubmit} className="flex flex-wrap gap-2">
            <Input
              id="cloudflare-tunnel-token"
              type="password"
              autoComplete="off"
              className="min-w-40 flex-1"
              value={token}
              onChange={(e) => onToken(e.target.value)}
              disabled={pending}
              placeholder={t('form.tokenPlaceholder')}
            />
            <Button type="submit" disabled={pending || !token.trim()}>
              {t(saving ? 'setup.connecting' : 'setup.connect')}
            </Button>
          </form>
        </Step>
      </ol>
    </div>
  )
}

// ref: c27c5fa2fa2b
