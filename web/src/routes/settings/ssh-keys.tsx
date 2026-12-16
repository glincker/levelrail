import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { SshKeysPage } from '@/components/settings/SshKeysPage'

export const Route = createFileRoute('/settings/ssh-keys')({
  component: SshKeysRoute,
})

function SshKeysRoute() {
  const { t } = useTranslation('settings')
  return (
    <PageTemplate
      icon={<KeyGlassIcon size="1.4em" />}
      title={t('sshKeys.title')}
      description={t('sshKeys.description')}
    >
      <SshKeysPage />
    </PageTemplate>
  )
}
