import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { PackageGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { AddonsCard } from '../../components/addons/AddonsCard'

export const Route = createFileRoute('/settings/addons')({
  component: AddonsPage,
})

function AddonsPage() {
  const { t } = useTranslation('addons')
  return (
    <PageTemplate
      icon={<PackageGlassIcon size="1.4em" />}
      title={t('title')}
      description={t('description')}
    >
      <AddonsCard />
    </PageTemplate>
  )
}
