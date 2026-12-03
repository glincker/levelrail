import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PencilGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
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
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger render={<Button variant="outline" size="sm" />}>
        <PencilGlassIcon size="1.3em" aria-hidden="true" />
        {t('organizationDetail.editProfile')}
      </DialogTrigger>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('organizationDetail.editTitle')}</DialogTitle>
        </DialogHeader>
        <OrgProfileCard
          organization={organization}
          canManage
          isDefault={isDefault}
          onSaved={() => {
            setOpen(false)
          }}
        />
      </DialogContent>
    </Dialog>
  )
}
