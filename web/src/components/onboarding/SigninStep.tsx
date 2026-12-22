import { useSuspenseQuery } from '@tanstack/react-query'
import { OAuthProviderRow } from '../OAuthProviderRow'
import { oauthSettingsQueryOptions } from '../../queries/oauth'

export default function SigninStep() {
  const { data } = useSuspenseQuery(oauthSettingsQueryOptions())
  return (
    <div className="space-y-2">
      {data.map((s) => (
        <OAuthProviderRow key={s.provider} settings={s} />
      ))}
    </div>
  )
}

// ref: f239b1cc235a
