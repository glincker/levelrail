import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  BadgeCheckGlassIcon,
  CheckGlassIcon,
  CopyGlassIcon,
} from '@thesvg/ui-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { InfoTip } from '@/components/kit'
import { Switch } from '@/components/ui/switch'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useBadgeSetting, useSetBadgeSetting } from '../queries/badge'
import { useServerBase } from '../lib/serverAddress'

// Matches the copy-row idiom GitSourceWebhookBanner/cli-access.tsx
// already established (code block + copy button in a muted bordered
// row); kept local for the same "no other page shows this exact shape"
// reason cli-access.tsx's own CopyCommand gives.
function CopySnippet({ text }: { text: string }) {
  const { t } = useTranslation('common')
  const [copied, setCopied] = useState(false)
  return (
    <div className="flex items-center gap-2 rounded-lg border border-input bg-muted/50 p-2">
      <code className="min-w-0 flex-1 overflow-x-auto text-xs break-all">
        {text}
      </code>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          void copyText(text, () => {
            setCopied(true)
            setTimeout(() => {
              setCopied(false)
            }, 2000)
          })
        }}
      >
        {copied ? (
          <CheckGlassIcon size="1.4em" aria-hidden="true" />
        ) : (
          <CopyGlassIcon size="1.4em" aria-hidden="true" />
        )}
        {copied ? t('actions.copied') : t('actions.copy')}
      </Button>
    </div>
  )
}

type FooterStyle = 'split' | 'light' | 'dark'

const FOOTER_STYLES: readonly FooterStyle[] = ['split', 'light', 'dark']
const FOOTER_FILES: Record<FooterStyle, string> = {
  split: 'deployed-with-split.svg',
  light: 'deployed-with-gradient-light.svg',
  dark: 'deployed-with-gradient-dark.svg',
}
const FOOTER_STYLE_KEYS = {
  split: 'badgeSettings.footerStyleSplit',
  light: 'badgeSettings.footerStyleLight',
  dark: 'badgeSettings.footerStyleDark',
} as const
const FOOTER_ASSET_BASE =
  'https://cdn.jsdelivr.net/gh/glincker/levelrail@main/docs/assets/brand'
const FOOTER_LINK = 'https://levelrail.com'

function footerBadgeSnippet(alt: string, style: FooterStyle): string {
  return `[![${alt}](${FOOTER_ASSET_BASE}/${FOOTER_FILES[style]})](${FOOTER_LINK})`
}

// BadgeSettingsCard is the opt-in toggle for the public deploy status
// badge (GET/PUT /api/v1/apps/{name}/badge, internal/api/app_badge.go):
// off by default, the opposite shape ExecAccessCard's own opt-out
// toggle establishes, since enabling it exposes this app's deploy
// status to anyone with the badge.svg URL. Rendered on the deploys
// index page alongside AutoRollbackCard/AutoRollbackSLOBurnCard, the
// other opt-in per-app deploy settings.
export function BadgeSettingsCard({ appName }: { appName: string }) {
  const { t } = useTranslation('deploys')
  const setting = useBadgeSetting(appName)
  const setBadge = useSetBadgeSetting(appName)
  const [footerStyle, setFooterStyle] = useState<FooterStyle>('split')
  const { base } = useServerBase()
  const badgeUrl = `${base}/api/v1/apps/${encodeURIComponent(appName)}/badge.svg`

  function toggle(next: boolean) {
    setBadge.mutate(next, {
      onSuccess: () => {
        toast.add({
          title: next
            ? t('badgeSettings.toast.enabled')
            : t('badgeSettings.toast.disabled'),
          type: 'success',
        })
      },
      onError: (error) => {
        toast.add({
          title: t('badgeSettings.toast.errorTitle'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <BadgeCheckGlassIcon className="size-5 text-muted-foreground" />
          {t('badgeSettings.title')}
          <InfoTip label={t('badgeSettings.infoTipLabel')}>
            {t('badgeSettings.description')}
          </InfoTip>
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="flex items-center justify-between gap-4">
          <p className="text-sm font-medium text-foreground">
            {t('badgeSettings.enabledLabel')}
          </p>
          <Switch
            checked={setting.data.enabled}
            onCheckedChange={toggle}
            disabled={setBadge.isPending}
            aria-label={t('badgeSettings.switchAriaLabel')}
          />
        </div>

        {setting.data.enabled && (
          <div className="space-y-2">
            <p className="text-sm font-medium text-foreground">
              {t('badgeSettings.embedLabel')}
            </p>
            <CopySnippet text={`![deploy status](${badgeUrl})`} />
          </div>
        )}

        <div className="space-y-2">
          <div className="flex items-center justify-between gap-2">
            <p className="text-sm font-medium text-foreground">
              {t('badgeSettings.footerLabel')}
            </p>
            <div
              role="group"
              aria-label={t('badgeSettings.footerStyleLabel')}
              className="flex gap-1"
            >
              {FOOTER_STYLES.map((style) => (
                <Button
                  key={style}
                  type="button"
                  size="sm"
                  variant={footerStyle === style ? 'secondary' : 'outline'}
                  aria-pressed={footerStyle === style}
                  onClick={() => {
                    setFooterStyle(style)
                  }}
                >
                  {t(FOOTER_STYLE_KEYS[style])}
                </Button>
              ))}
            </div>
          </div>
          <CopySnippet
            text={footerBadgeSnippet(t('badgeSettings.footerAlt'), footerStyle)}
          />
        </div>
      </CardContent>
    </Card>
  )
}
