import { useMemo } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon, LayersGlassIcon } from '@thesvg/ui-react'
import { useAppGroup } from '../queries/appGroup'
import { STATUS_DOT_COLOR } from '../lib/appStatus'
import { statusText } from '../lib/statusText'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import {
  ROW_LINK_OVERLAY,
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { ServiceActions } from './ServiceActions'
import type { AppDetail } from '../types/appDetail'
import { TruncatedText } from '@/components/ui/TruncatedText'

// A suspense query primed by the route's loader; fetch failures surface
// through the route's errorComponent (routes/apps/$name.tsx), not locally.
export function AppServicesPanel({ appName }: { appName: string }) {
  const { t } = useTranslation('common')
  useTranslation('statusText', { useSuspense: false })
  const { t: tSvc } = useTranslation('appServices')
  const { data: group } = useAppGroup(appName)
  const hasDependsOn = group.services.some(
    (svc) => svc.depends_on && svc.depends_on.length > 0,
  )
  const multi = group.services.length > 1
  const columns = useMemo<ResponsiveColumn<AppDetail>[]>(
    () => [
      {
        id: 'service',
        header: tSvc('panel.service'),
        primary: true,
        cell: (svc) => (
          <span className="relative flex flex-wrap items-center gap-1">
            <Link
              to="/apps/$name/overview"
              params={{ name: svc.name }}
              className={`hover:underline ${ROW_LINK_OVERLAY}`}
            >
              {svc.name}
            </Link>
            {svc.name === appName ? (
              <Badge variant="muted" className="px-1.5 text-xs">
                {tSvc('panel.thisApp')}
              </Badge>
            ) : null}
            {multi ? (
              <Link
                to="/apps/$name/logs"
                params={{ name: svc.name }}
                aria-label={tSvc('composeDeploy.serviceLogsLabel', {
                  name: svc.name,
                })}
                className="relative z-10 text-xs text-muted-foreground underline"
              >
                {tSvc('composeDeploy.serviceLogs')}
              </Link>
            ) : null}
          </span>
        ),
      },
      {
        id: 'image',
        header: tSvc('panel.image'),
        priority: 2,
        cell: (svc) => (
          <TruncatedText
            as="span"
            text={svc.image}
            className="block truncate font-mono text-xs text-muted-foreground"
          />
        ),
      },
      {
        id: 'port',
        header: tSvc('panel.port'),
        width: 'w-20',
        cell: (svc) => (
          <span className="text-xs text-muted-foreground">{svc.port}</span>
        ),
      },
      {
        id: 'domains',
        header: tSvc('panel.domains'),
        priority: 2,
        cell: (svc) => (
          <span className="text-xs text-muted-foreground">
            {svc.domains && svc.domains.length > 0 ? (
              <span className="flex items-center gap-1">
                <GlobeGlassIcon
                  className="size-5 shrink-0"
                  aria-hidden="true"
                />
                {svc.domains[0]}
                {svc.domains.length > 1 ? ` +${svc.domains.length - 1}` : ''}
              </span>
            ) : (
              <span className="italic text-muted-foreground/60">
                {tSvc('panel.noDomain')}
              </span>
            )}
          </span>
        ),
      },
      ...(multi
        ? [
            {
              id: 'actions',
              header: tSvc('actions'),
              priority: 1 as const,
              // Fixed table layout: the stepper, Apply and restart need their full width.
              width: 'w-60',
              cell: (svc: AppDetail) => (
                <ServiceActions svc={svc} appName={appName} />
              ),
            },
          ]
        : []),
      ...(hasDependsOn
        ? [
            {
              id: 'dependsOn',
              header: tSvc('panel.dependsOn'),
              priority: 3 as const,
              cell: (svc: AppDetail) => (
                <span className="text-xs text-muted-foreground">
                  {svc.depends_on && svc.depends_on.length > 0 ? (
                    svc.depends_on.join(', ')
                  ) : (
                    <span className="italic text-muted-foreground/60">
                      {tSvc('panel.none')}
                    </span>
                  )}
                </span>
              ),
            },
          ]
        : []),
    ],
    [appName, hasDependsOn, multi, tSvc],
  )

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <LayersGlassIcon className="size-5" />
          {tSvc('panel.title')}
        </CardTitle>
        <CardDescription>
          {multi
            ? tSvc('panel.multi', { count: group.services.length })
            : tSvc('panel.single')}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="flex items-center gap-2 text-sm">
          <span
            className={`size-2 rounded-full ${STATUS_DOT_COLOR[group.status.variant]}`}
            aria-hidden="true"
          />
          <span className="text-muted-foreground">
            {tSvc('panel.groupStatus')}
          </span>
          <Badge variant={group.status.variant}>
            {statusText(group.status.label)}
          </Badge>
        </div>

        <ResponsiveTable
          rows={group.services}
          columns={columns}
          getRowId={(svc) => svc.name}
          ariaLabel={t('tableLabels.appServices')}
          flush
        />
      </CardContent>
    </Card>
  )
}
