import { useTranslation } from 'react-i18next'
import { HelpLink } from '@/components/HelpLink'
import { InlineDisclosure } from '@/components/ui/inline-disclosure'

const HEADER = 'Authorization: Bearer <token>'

function example(url: string): string {
  return `curl -X POST ${url}/ofrep/v1/evaluate/flags/<flag-key> \\
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \\
  -d '{"context":{"targetingKey":"user-42"}}'`
}

/** How to point an OpenFeature (OFREP) SDK at this server. It never shows or creates a token. */
export function FeatureFlagSdkHelp() {
  const { t } = useTranslation('common')
  const url = window.location.origin
  return (
    <InlineDisclosure summary={t('featureFlagSdk.summary')} lazy>
      <div className="space-y-2 text-xs">
        <p className="text-muted-foreground">{t('featureFlagSdk.intro')}</p>
        <dl className="grid gap-x-3 gap-y-1 sm:grid-cols-[auto_1fr]">
          <dt>{t('featureFlagSdk.url')}</dt>
          <dd>
            <code className="break-all select-all">{url}</code>
          </dd>
          <dt>{t('featureFlagSdk.header')}</dt>
          <dd>
            <code className="break-all">{HEADER}</code>
          </dd>
        </dl>
        <pre className="whitespace-pre-wrap break-all rounded-md border border-border p-2">
          <code>{example(url)}</code>
        </pre>
        <p className="text-tone-warning">{t('featureFlagSdk.serverOnly')}</p>
        <HelpLink
          path="/feature-flags"
          label={t('featureFlagSdk.docs')}
          variant="inline"
        />
      </div>
    </InlineDisclosure>
  )
}

// ref: 43adec4c0689
