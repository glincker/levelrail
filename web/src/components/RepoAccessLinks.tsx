import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import type { GitHubAccessLink } from '../hooks/useConnectedRepos'

export function RepoAccessLinks({ links }: { links: GitHubAccessLink[] }) {
  const { t } = useTranslation('newApp')
  return (
    <ul className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
      {links.map((link) => (
        <li key={link.id}>
          <a
            href={link.url}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1 underline"
          >
            {t('source.repos.addAccess', { account: link.account })}
            <ExternalLinkGlassIcon className="size-4.5" aria-hidden="true" />
          </a>
        </li>
      ))}
    </ul>
  )
}

// ref: 10b6442e1c47
