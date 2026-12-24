import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CircleAlertGlassIcon,
  CircleDashedGlassIcon,
} from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import {
  useUpdateAccessSetup,
  type AccessCheck,
  type AccessField,
  type AccessMode,
  type AccessOption,
  type AccessSetup,
} from '../../queries/accessSetup'
import { dashboardTarget, passing } from '../../lib/accessSetup'
import { useDomainUrl } from '../overview/useAppUrl'

const CHECK_IDS = [
  'public_ip',
  'encryption',
  'domain',
  'dns',
  'primary_domain',
  'dashboard_url',
  'tunnel_enabled',
  'connector',
  'public_hostname',
] as const

type CheckId = (typeof CHECK_IDS)[number]

// Passing details for these ids are plain values (addresses, names), not prose.
const VALUE_DETAIL: readonly CheckId[] = [
  'public_ip',
  'domain',
  'primary_domain',
  'dashboard_url',
  'public_hostname',
]

function knownId(id: string): CheckId | undefined {
  return CHECK_IDS.find((c) => c === id)
}

const ICONS = {
  ok: <CheckGlassIcon className="size-4.5 text-tone-success" />,
  warn: <CircleAlertGlassIcon className="size-4.5 text-tone-warning" />,
  missing: <CircleDashedGlassIcon className="size-4.5 text-tone-warning" />,
}

function DomainForm({ initial }: { initial: string }) {
  const { t } = useTranslation('accessSetup')
  const save = useUpdateAccessSetup()
  const [value, setValue] = useState(initial)
  return (
    <form
      className="flex w-full flex-wrap items-center gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate({ mode: 'domain', domain: value.trim() })
      }}
    >
      <Input
        aria-label={t('check.domain.label')}
        className="h-8 w-full max-w-64 font-mono"
        placeholder={t('check.domain.placeholder')}
        value={value}
        onChange={(e) => {
          setValue(e.target.value)
        }}
      />
      <Button
        type="submit"
        size="sm"
        variant="outline"
        disabled={save.isPending || value.trim() === initial}
      >
        {t('check.domain.save')}
      </Button>
      {save.error ? (
        <span role="alert" className="text-xs text-destructive">
          {save.error.message}
        </span>
      ) : null}
    </form>
  )
}

interface FixProps {
  check: AccessCheck
  option: AccessOption
  setup: AccessSetup
  isRoot: boolean
  onView: (mode: AccessMode) => void
  onApply: (field: AccessField, to: string) => void
  onRecheck: () => void
}

function Fix({
  check,
  option,
  setup,
  isRoot,
  onView,
  onApply,
  onRecheck,
}: FixProps) {
  const { t } = useTranslation('accessSetup')
  const id = knownId(check.id)
  const toUrl = useDomainUrl()
  if (id === 'domain' && isRoot) {
    const initial = setup.domain || passing(option, 'domain')
    return <DomainForm key={initial} initial={initial} />
  }
  if (check.state === 'ok') return null
  // Tunnel hostnames are only reported to administrators.
  if (id === 'public_hostname' && !isRoot) return null
  if (id === 'encryption') {
    return (['domain', 'tunnel'] as const).map((m) => (
      <Button
        key={m}
        type="button"
        size="xs"
        variant="outline"
        onClick={() => {
          onView(m)
        }}
      >
        {t(`check.encryption.${m}`)}
      </Button>
    ))
  }
  if (id === 'dns') {
    return (
      <Button type="button" size="xs" variant="outline" onClick={onRecheck}>
        {t('check.dns.recheck')}
      </Button>
    )
  }
  if (
    id === 'tunnel_enabled' ||
    id === 'connector' ||
    id === 'public_hostname'
  ) {
    return (
      <Link
        to="/settings/cloudflare-tunnel"
        className={cn(buttonVariants({ size: 'xs', variant: 'outline' }))}
      >
        {t(`check.${id}.fix`)}
      </Link>
    )
  }
  if (!isRoot) return null
  if (id === 'primary_domain') {
    const domain = passing(option, 'domain')
    return domain ? (
      <Button
        type="button"
        size="xs"
        onClick={() => {
          onApply('primary_domain', domain)
        }}
      >
        {t('check.primary_domain.fix')}
      </Button>
    ) : null
  }
  if (id === 'dashboard_url') {
    const host = dashboardTarget(option)
    if (!host) return null
    const url = toUrl(host)
    const here =
      window.location.protocol === 'https:' &&
      window.location.host === new URL(url).host
    return here ? (
      <Button
        type="button"
        size="xs"
        onClick={() => {
          onApply('dashboard_url', url)
        }}
      >
        {t('check.dashboard_url.fix')}
      </Button>
    ) : (
      <a
        href={`${url}/domains#access`}
        className={cn(buttonVariants({ size: 'xs', variant: 'outline' }))}
      >
        {t('check.dashboard_url.open', { host })}
      </a>
    )
  }
  return null
}

export function AccessChecks(props: Omit<FixProps, 'check'>) {
  const { t } = useTranslation('accessSetup')
  const { option } = props
  const detail = (c: AccessCheck, id: CheckId) => {
    if (c.state === 'ok' && VALUE_DETAIL.includes(id)) return c.detail
    if (id === 'public_hostname' && !props.isRoot) {
      return t('check.public_hostname.hidden')
    }
    if (id === 'dashboard_url') {
      return c.detail.startsWith('http') ? c.detail : t('suggestion.unset')
    }
    return t(`check.${id}.${c.state}` as 'check.dns.ok', {
      domain: passing(option, 'domain'),
    })
  }
  return (
    <ul className="divide-y divide-border">
      {option.checks.map((c) => {
        const id = knownId(c.id)
        return (
          <li
            key={c.id}
            className="flex flex-wrap items-center gap-x-3 gap-y-1 py-1.5 text-sm"
          >
            <span className="flex items-center gap-1.5">
              <span aria-hidden="true">{ICONS[c.state]}</span>
              <span className="sr-only">{t(`checkState.${c.state}`)}</span>
              <span className="font-medium">
                {id ? t(`check.${id}.label`) : c.label}
              </span>
            </span>
            <span className="min-w-0 text-xs break-words text-muted-foreground">
              {id ? detail(c, id) : c.detail}
            </span>
            <span className="flex flex-wrap items-center gap-2 sm:ml-auto">
              <Fix {...props} check={c} />
            </span>
          </li>
        )
      })}
    </ul>
  )
}

// ref: 9732868d3efe
