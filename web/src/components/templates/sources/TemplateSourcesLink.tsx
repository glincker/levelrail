import { Link } from '@tanstack/react-router'
import { GitBranchGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'

export default function TemplateSourcesLink() {
  const { t } = useTranslation('templateSources')
  const { can } = useAbilities()
  if (!can('root')) return null
  return (
    <Button
      size="sm"
      variant="outline"
      render={<Link to="/templates/sources" />}
      nativeButton={false}
    >
      <GitBranchGlassIcon size="1.4em" />
      {t('title')}
    </Button>
  )
}

// ref: 1ee5910b2c9a
