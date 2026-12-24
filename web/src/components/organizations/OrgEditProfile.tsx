import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PencilGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import type { OrganizationResource } from '../../types/organization'
import { OrgProfileCard } from './OrgProfileCard'

// Replaces the always-open profile form: the page stays about the content.
export function OrgEditProfile({
  organization,
  isDefault,
}: {
  organization: OrganizationResource
  isDefault: boolean
}) {
  const { t } = useTranslation('settings')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        variant="outline"
        size="sm"
        onClick={() => {
          setOpen(true)
        }}
      >
        <PencilGlassIcon size="1.3em" aria-hidden="true" />
        {t('organizationDetail.editProfile')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="md"
        title={t('organizationDetail.editTitle')}
        focusBody
      >
        <div className="grid gap-4">
          <OrgProfileCard
            organization={organization}
            canManage
            isDefault={isDefault}
            onSaved={() => {
              setOpen(false)
            }}
          />
        </div>
      </ModalShell>
    </>
  )
}
