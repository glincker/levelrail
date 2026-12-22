import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { BrandIcon } from '@/components/BrandIcon'
import { TelemetryLed } from '@/components/ui/TelemetryPanel'
import { HelpLink } from '@/components/HelpLink'
import type { useDockerDegraded } from './useDockerDegraded'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { FloatingBar } from './ShellBanner'

export function DockerDegradedBanner({
  state,
}: {
  state: ReturnType<typeof useDockerDegraded>
}) {
  const { t } = useTranslation('images')
  if (!state.visible) return null
  return (
    <FloatingBar>
      <BrandIcon name="docker" className="size-5 shrink-0" />
      <TelemetryLed state="fault" />
      <TruncatedText
        text={t('dockerDegraded.message')}
        className="min-w-0 md:whitespace-normal"
      />
      <HelpLink
        path="/troubleshooting"
        label={t('dockerDegraded.guide')}
        variant="inline"
        className="hidden shrink-0 text-xs md:inline-flex"
      />
      <Button
        size="sm"
        variant="ghost"
        className="shrink-0"
        render={<Link to="/images" />}
      >
        {t('dockerDegraded.details')}
      </Button>
      <Button
        type="button"
        size="sm"
        variant="outline"
        className="hidden md:inline-flex"
        disabled={state.checking}
        onClick={state.recheck}
      >
        {state.checking
          ? t('dockerDegraded.rechecking')
          : t('dockerDegraded.recheck')}
      </Button>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        className="shrink-0"
        aria-label={t('dockerDegraded.dismiss')}
        title={t('dockerDegraded.dismiss')}
        onClick={state.dismiss}
      >
        <XGlassIcon size="1.4em" />
      </Button>
    </FloatingBar>
  )
}
