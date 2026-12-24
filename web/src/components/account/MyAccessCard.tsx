import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  CircleMinusGlassIcon,
  KeyGlassIcon,
  LayersGlassIcon,
  LockGlassIcon,
  RocketGlassIcon,
  ServerGlassIcon,
  SettingsGlassIcon,
  ShieldCheckGlassIcon,
  UsersGlassIcon,
} from '@thesvg/ui-react'
import {
  Card,
  CardAction,
  CardContent,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { GlassTile } from '@/components/ui/glass-tile'
import { InfoTip } from '@/components/ui/info-tip'
import { CardError, CardLoading, RailRow } from './AccountCardStates'
import { myAccessQueryOptions } from '../../queries/myAccess'

const AREA_ICON: Record<string, ReactNode> = {
  view: <LayersGlassIcon />,
  deploy: <RocketGlassIcon />,
  configure: <SettingsGlassIcon />,
  secrets_read: <KeyGlassIcon />,
  sensitive_write: <LockGlassIcon />,
  users_and_access: <UsersGlassIcon />,
  platform_settings: <ServerGlassIcon />,
}

function Chips({ items, empty }: { items: string[]; empty: string }) {
  if (items.length === 0) return empty
  return (
    <span className="mt-1 flex flex-wrap gap-1">
      {items.map((item) => (
        <Badge
          key={item}
          className="h-auto min-h-(--glinr-badge-h) max-w-full shrink whitespace-normal"
        >
          {item}
        </Badge>
      ))}
    </span>
  )
}

export function MyAccessCard() {
  const { t } = useTranslation('settings')
  const { data, isPending, isError, isFetching, refetch } = useQuery(
    myAccessQueryOptions(),
  )
  const allowed = data?.capabilities.filter((c) => c.allowed) ?? []
  const missing = data?.capabilities.filter((c) => !c.allowed) ?? []
  const areaName = (key: string) =>
    t(`accountPage.access.areas.${key}`, { defaultValue: key })
  const manage = t('accountPage.signIn.manage')
  const linkClass = cn(buttonVariants({ variant: 'outline', size: 'sm' }))
  return (
    <Card id="access" className="scroll-mt-24">
      <CardHeader className="items-center">
        <CardTitle className="flex items-center gap-2">
          {t('accountPage.access.title')}
          <InfoTip label={t('accountPage.access.title')}>
            {t('accountPage.access.description')}
          </InfoTip>
        </CardTitle>
        {data ? (
          <CardAction className="self-center">
            <Badge>
              {t(`accountPage.access.tiers.${data.tier}`, {
                defaultValue: data.tier,
              })}
            </Badge>
          </CardAction>
        ) : null}
      </CardHeader>
      <CardContent className="-mt-4 -mb-2 text-sm">
        {isPending ? <CardLoading rows={3} /> : null}
        {isError ? (
          <CardError
            retrying={isFetching}
            onRetry={() => {
              void refetch()
            }}
          />
        ) : null}
        {data ? (
          <>
            <RailRow
              icon={
                <GlassTile size="sm">
                  <UsersGlassIcon />
                </GlassTile>
              }
              title={t('accountPage.access.teams')}
              hint={
                <Chips
                  items={data.teams.map(
                    (team) => `${team.name} (${team.role})`,
                  )}
                  empty={t('accountPage.access.noTeams')}
                />
              }
              control={
                <Link
                  to="/settings/teams"
                  aria-label={`${manage}: ${t('accountPage.access.teams')}`}
                  className={linkClass}
                >
                  {manage}
                </Link>
              }
            />
            <RailRow
              icon={
                <GlassTile size="sm">
                  <ShieldCheckGlassIcon />
                </GlassTile>
              }
              title={t('accountPage.access.policies')}
              hint={
                <Chips
                  items={data.policies.map((p) => p.name)}
                  empty={t('accountPage.access.noPolicies')}
                />
              }
              control={
                <Link
                  to="/settings/iam-policies"
                  aria-label={`${manage}: ${t('accountPage.access.policies')}`}
                  className={linkClass}
                >
                  {manage}
                </Link>
              }
            />
            <ul
              aria-label={t('a11y.tables.myAccess', { ns: 'common' })}
              className="grid grid-cols-2 gap-1.5 py-2 text-xs"
            >
              {allowed.map((c) => (
                <li
                  key={c.key}
                  className="flex items-center gap-2 rounded-inner bg-foreground/5 px-2 py-1"
                >
                  <span
                    aria-hidden="true"
                    className="text-tone-success [&_svg]:size-5"
                  >
                    {AREA_ICON[c.key] ?? <CircleCheckGlassIcon />}
                  </span>
                  <span className="min-w-0 leading-tight">
                    {areaName(c.key)}
                    <span className="sr-only">
                      {`: ${t('accountPage.access.allowed')}`}
                    </span>
                  </span>
                </li>
              ))}
              {/* What is missing is what needs an action, so it gets a full row and a link. */}
              {missing.map((c) => (
                <li
                  key={c.key}
                  className="col-span-2 flex items-center gap-2 rounded-inner bg-tone-warning-soft px-2 py-1.5"
                >
                  <span
                    aria-hidden="true"
                    className="text-muted-foreground [&_svg]:size-5"
                  >
                    {AREA_ICON[c.key] ?? <CircleMinusGlassIcon />}
                  </span>
                  <span className="min-w-0 flex-1">
                    {areaName(c.key)}
                    <span className="block text-muted-foreground">
                      {t('accountPage.access.missing', {
                        ability: c.required_ability,
                      })}
                    </span>
                  </span>
                  <Link
                    to="/settings/roles"
                    aria-label={t('accountPage.access.requestLabel', {
                      area: areaName(c.key),
                    })}
                    className={linkClass}
                  >
                    {t('accountPage.access.request')}
                  </Link>
                </li>
              ))}
            </ul>
          </>
        ) : null}
      </CardContent>
    </Card>
  )
}
