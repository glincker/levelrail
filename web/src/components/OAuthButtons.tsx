import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { UniversityGlassIcon } from '@thesvg/ui-react'
import type { PublicOAuthProvider } from '../queries/oauth'
import { publicOAuthProvidersQueryOptions } from '../queries/oauth'
import { devModeQueryOptions } from '../queries/devMode'
import { usePublicSAMLProviders } from '../queries/sso'
import { isFeatureVisible } from '../lib/experimental'
import { withReturnPath } from '../lib/connectionState'
import { PROVIDER_NAMES, brandKeyFor } from '../lib/oauthProviders'
import { BrandTile } from './BrandLogoBadge'
import { Button } from './ui/button'
import { SSOEmailRoute } from './SSOEmailRoute'

// Real top-level navigation (<a href>, not a fetch): the browser must
// leave the SPA to reach the provider's own consent screen.
function startOAuthURL(provider: string): string {
  return withReturnPath(
    `/api/v1/auth/oauth/${encodeURIComponent(provider)}/start`,
  )
}

function startSAMLURL(id: string): string {
  return withReturnPath(`/api/v1/auth/saml/${encodeURIComponent(id)}/login`)
}

// Only rendered for enabled providers; a failed query just means no
// buttons show.
export function OAuthButtons() {
  const { t } = useTranslation('common')
  const { data } = useQuery(publicOAuthProvidersQueryOptions())
  const devMode = useQuery(devModeQueryOptions())
  const samlOn = isFeatureVisible('saml-scim', devMode.data?.experimental ?? [])
  const saml = usePublicSAMLProviders(samlOn)
  const enabled = (data ?? []).filter((p) => p.enabled)
  const samlProviders = samlOn ? (saml.data ?? []) : []
  if (enabled.length === 0 && samlProviders.length === 0) {
    return null
  }

  return (
    <div className="flex w-full flex-col gap-2">
      <div className="flex items-center gap-3 text-xs text-muted-foreground">
        <span className="h-px flex-1 bg-border" />
        {t('foundation.signIn.or')}
        <span className="h-px flex-1 bg-border" />
      </div>
      {samlOn ? <SSOEmailRoute /> : null}
      {samlProviders.map((p) => (
        <Button
          key={p.id}
          type="button"
          variant="outline"
          size="lg"
          className="h-auto min-h-12 w-full justify-start gap-3 rounded-xl! px-4 py-2 shadow-(--glinr-elev-1)"
          render={<a href={startSAMLURL(p.id)} />}
        >
          <span className="flex size-6 items-center justify-center rounded bg-muted text-muted-foreground">
            <UniversityGlassIcon size="1.4em" aria-hidden="true" />
          </span>
          {t('foundation.signIn.continueWith', { provider: p.name })}
        </Button>
      ))}
      <ProviderButtons providers={enabled} />
    </div>
  )
}

export function ProviderButtons({
  providers,
  onPreview,
}: {
  providers: PublicOAuthProvider[]
  onPreview?: (name: string) => void
}) {
  const { t } = useTranslation('common')
  const nameFor = (p: PublicOAuthProvider): string =>
    p.provider === 'oidc'
      ? p.display_name || t('foundation.signIn.sso')
      : (PROVIDER_NAMES[p.provider] ?? p.provider)

  return (
    <>
      {' '}
      {providers.map((p) => {
        const name = nameFor(p)
        return (
          <Button
            key={p.provider}
            type="button"
            variant="outline"
            size="lg"
            className="h-auto min-h-12 w-full justify-start gap-3 rounded-xl! px-4 py-2 shadow-(--glinr-elev-1)"
            render={
              onPreview ? undefined : <a href={startOAuthURL(p.provider)} />
            }
            onClick={onPreview ? () => onPreview(name) : undefined}
          >
            <BrandTile
              name={brandKeyFor(p.provider)}
              label={name}
              size="sm"
              className="size-6 rounded"
            />
            <span className="min-w-0 whitespace-normal break-words text-start">
              {t('foundation.signIn.continueWith', { provider: name })}
            </span>
          </Button>
        )
      })}
    </>
  )
}
