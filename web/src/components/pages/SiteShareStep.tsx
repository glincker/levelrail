import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { appDetailQueryOptions } from '../../queries/apps'
import { SiteUrlChip } from './SiteSuccess'

/** What brings visitors to a quiet site: its link to open or copy, or a domain when it has none. */
export function SiteShareStep({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('pagesSites')
  const app = useQuery({ ...appDetailQueryOptions(name), retry: false })
  if (!app.data) return null
  if (app.data.domains?.length) return <SiteUrlChip name={name} />
  return (
    <Button
      size="xs"
      variant="outline"
      render={
        <Link to="/pages/$name" params={{ name }} search={{ tab: 'domains' }} />
      }
    >
      {t('success.chip.domain')}
    </Button>
  )
}
