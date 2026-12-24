import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { GlassTile, type GlassTileTone } from '@/components/ui/glass-tile'
import { useAccessSetup } from '../../queries/accessSetup'

function Action({
  tone,
  icon,
  title,
  body,
  children,
}: {
  tone: GlassTileTone
  icon: ReactNode
  title: string
  body: string
  children: ReactNode
}) {
  return (
    <Card size="sm">
      <CardContent className="flex flex-wrap items-center gap-3">
        <GlassTile tone={tone}>{icon}</GlassTile>
        <div className="min-w-0 flex-1 basis-60">
          <h2 className="text-sm font-semibold">{title}</h2>
          <p className="text-sm text-muted-foreground">{body}</p>
        </div>
        <div className="ml-auto">{children}</div>
      </CardContent>
    </Card>
  )
}

/** The one thing worth doing next; nothing when nothing is. */
export function DomainsNextAction({
  attention,
  httpsOff,
  dashboardSet,
  onShowAttention,
  onSetDashboard,
}: {
  attention: number
  httpsOff: boolean | undefined
  dashboardSet: boolean | undefined
  onShowAttention: () => void
  onSetDashboard: () => void
}) {
  const { t } = useTranslation('domains')
  const { data: setup } = useAccessSetup()

  if (attention > 0) {
    return (
      <Action
        tone="warning"
        icon={<TriangleAlertGlassIcon />}
        title={t('next.attentionTitle', { count: attention })}
        body={t('next.attentionBody')}
      >
        <Button type="button" size="sm" onClick={onShowAttention}>
          {t('next.show')}
        </Button>
      </Action>
    )
  }

  // The server's suggestion covers domain settings, so it replaces these two.
  const suggested = setup?.suggestion
  if (
    suggested &&
    !suggested.dismissed &&
    suggested.changes.length + suggested.notes.length > 0
  ) {
    return null
  }

  if (httpsOff) {
    return (
      <Action
        tone="accent"
        icon={<ShieldCheckGlassIcon />}
        title={t('next.httpsTitle')}
        body={t('statusBar.httpsTip')}
      >
        <Link
          to="/settings/platform/https"
          className={buttonVariants({ size: 'sm' })}
        >
          {t('statusBar.enableHttps')}
        </Link>
      </Action>
    )
  }

  if (dashboardSet === false) {
    return (
      <Action
        tone="accent"
        icon={<ShieldCheckGlassIcon />}
        title={t('next.dashboardTitle')}
        body={t('dashboardDomain.needs')}
      >
        <Button type="button" size="sm" onClick={onSetDashboard}>
          {t('dashboardDomain.set')}
        </Button>
      </Action>
    )
  }

  return null
}
