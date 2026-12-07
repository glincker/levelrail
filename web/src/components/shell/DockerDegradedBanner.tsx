import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { BrandIcon } from '@/components/BrandIcon'
import { TelemetryLed } from '@/components/ui/TelemetryPanel'
import { HelpLink } from '@/components/HelpLink'
import type { useDockerDegraded } from './useDockerDegraded'

// Shared shell warning: a compact floating card, severity carried by ring and icon.
export function FloatingBar({ children }: { children: React.ReactNode }) {
  return (
    <div
      role="alert"
      className="mx-3 mt-2 flex w-fit max-w-[calc(100%-1.5rem)] shrink-0 flex-wrap items-center gap-2 self-center rounded-(--glinr-radius-card) bg-card py-1 pr-1 pl-3 text-sm text-foreground shadow-floating ring-1 ring-destructive/40 [&>[aria-hidden]]:text-tone-danger"
    >
      {children}
    </div>
  )
}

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
      <span className="min-w-0 truncate">{t('dockerDegraded.message')}</span>
      <HelpLink
        path="/troubleshooting"
        label={t('dockerDegraded.guide')}
        variant="inline"
        className="shrink-0 text-xs"
      />
      <Button size="sm" variant="ghost" render={<Link to="/images" />}>
        {t('dockerDegraded.details')}
      </Button>
      <Button
        type="button"
        size="sm"
        variant="outline"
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
        aria-label={t('dockerDegraded.dismiss')}
        title={t('dockerDegraded.dismiss')}
        onClick={state.dismiss}
      >
        <XGlassIcon size="1.4em" />
      </Button>
    </FloatingBar>
  )
}
