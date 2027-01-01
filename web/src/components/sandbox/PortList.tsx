import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Badge } from '@/components/ui/badge'
import { useOpenedPorts } from '../../queries/instabox'

export function PortList({ account, box }: { account: string; box: string }) {
  const t = useUntypedNamespaceT('instabox')
  const ports = useOpenedPorts(account, box)
  if (!ports?.length) return null
  return (
    <div className="space-y-2">
      <h4 className="text-sm font-medium">{t('port.opened')}</h4>
      <ul className="space-y-1.5 text-sm">
        {ports.map((p) => (
          <li key={p.port} className="flex flex-wrap items-center gap-2">
            <span className="font-mono tabular-nums">{p.port}</span>
            <Badge variant={p.access === 'public' ? 'warning' : 'muted'}>
              {t(p.access === 'public' ? 'port.public' : 'port.private')}
            </Badge>
            {p.access === 'public' && /^https?:\/\//.test(p.url) ? (
              <a
                href={p.url}
                target="_blank"
                rel="noreferrer"
                className="min-w-0 break-all underline underline-offset-2"
              >
                {p.url}
              </a>
            ) : (
              <span className="text-muted-foreground">
                {t('port.linkShownOnce')}
              </span>
            )}
          </li>
        ))}
      </ul>
    </div>
  )
}

// ref: 0f588bd6449b
