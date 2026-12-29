import { Button } from '@/components/ui/button'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { useRegistryGitSources } from '../../queries/registryCredentials'
import { BrandTile } from '../BrandLogoBadge'

/** GitTokenLogin offers one click sign-in with a connected git account; renders nothing without one. */
export function GitTokenLogin({
  host,
  brand,
  pending,
  onUse,
}: Readonly<{
  host: string
  brand: string
  pending: boolean
  onUse: (connectionId: string) => void
}>) {
  const t = useUntypedNamespaceT('registryCredentials')
  const { data } = useRegistryGitSources(host)
  if (!data?.candidates.length) return null

  return (
    <div className="space-y-2 rounded-lg border border-border p-3">
      <div className="flex flex-wrap gap-2">
        {data.candidates.map((c) => (
          <Button
            key={c.ref}
            type="button"
            variant="outline"
            disabled={pending}
            onClick={() => {
              onUse(c.ref)
            }}
          >
            <BrandTile name={brand} label={c.label} size="xs" />
            {t('fromGit.use', { account: c.owner_label || c.label })}
          </Button>
        ))}
      </div>
      <p className="text-xs text-muted-foreground">{t('fromGit.note')}</p>
    </div>
  )
}

// ref: 3f1fd5955e39
