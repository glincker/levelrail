import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { WhyDisabled } from './WhyDisabled'
import { useQueryClient } from '@tanstack/react-query'
import {
  PlusGlassIcon,
  TriangleAlertGlassIcon,
  UniversityGlassIcon,
} from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Field, FieldLabel } from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { Textarea } from '@/components/ui/textarea'
import {
  organizationKeys,
  useCreateOrganization,
} from '../queries/organizations'
import {
  ORG_DESCRIPTION_MAX,
  patchOrganization,
} from '../queries/organizationProfile'
import { OrgBanner, OrgDesignPicker } from './organizations/OrgDesign'
import type { OrgAccentId, OrgBannerId } from '@/lib/orgPresets'
import { TruncatedText } from '@/components/ui/TruncatedText'

// A single name field, mirroring CreateProjectDialog exactly: an
// organization is purely a label grouping projects, no owner or member
// list of its own (internal/api/organizations.go's own doc comment).
export function CreateOrganizationDialog() {
  const [open, setOpen] = useState(false)
  const { t } = useTranslation('settings')
  const queryClient = useQueryClient()
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [banner, setBanner] = useState<OrgBannerId>('default')
  const [accent, setAccent] = useState<OrgAccentId>('blue')
  const [saving, setSaving] = useState(false)
  const [designError, setDesignError] = useState('')
  const createOrganization = useCreateOrganization()

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setName('')
      setDescription('')
      setBanner('default')
      setAccent('blue')
      setDesignError('')
      createOrganization.reset()
    }
  }

  function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    const trimmed = name.trim()
    if (!trimmed) {
      return
    }
    createOrganization.mutate(trimmed, {
      onSuccess: (created) => {
        void finish(created)
      },
    })
  }

  async function finish(created: { id: string; name: string }) {
    // The create endpoint takes a name only; the look is saved right after.
    const patch = {
      ...(description.trim() ? { description: description.trim() } : {}),
      ...(banner !== 'default' ? { banner } : {}),
      ...(accent !== 'blue' ? { accent } : {}),
    }
    if (Object.keys(patch).length > 0) {
      setSaving(true)
      try {
        await patchOrganization(created.id, patch)
        void queryClient.invalidateQueries({
          queryKey: organizationKeys.list(),
        })
      } catch (err) {
        setSaving(false)
        setDesignError(err instanceof Error ? err.message : String(err))
        return
      }
      setSaving(false)
    }
    handleOpenChange(false)
    toast.add({
      title: t('organizationDetail.created', { name: created.name }),
      type: 'success',
    })
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={setOpen}
      size="md"
      trigger={
        <DialogTrigger render={<Button size="sm" />}>
          <PlusGlassIcon size="1.4em" />
          {t('organizationDetail.newTitle')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle className="flex items-center gap-2">
            <UniversityGlassIcon className="size-5 text-muted-foreground" />
            {t('organizationDetail.newTitle')}
          </DialogTitle>
          <DialogDescription>
            {t('organizationDetail.newHint')}
          </DialogDescription>
        </ModalHeader>
        <form onSubmit={handleSubmit} className="space-y-4">
          <div
            data-org-accent={accent}
            className="overflow-hidden rounded-(--glinr-radius-card) ring-1 ring-foreground/10"
          >
            <OrgBanner banner={banner} accent={accent} className="h-16" />
            <TruncatedText
              as="p"
              text={name.trim() || t('organizationDetail.previewName')}
              className="truncate px-3 py-2 text-sm font-medium text-(--org-accent-fg)"
            />
          </div>
          <Field>
            <FieldLabel htmlFor="organization-name">
              {t('organizationDetail.nameLabel')}
            </FieldLabel>
            <Input
              id="organization-name"
              placeholder="e.g. Acme Inc"
              value={name}
              onChange={(e) => {
                setName(e.target.value)
              }}
              autoFocus
            />
          </Field>

          <Field>
            <FieldLabel htmlFor="organization-description">
              {t('organizationDetail.newDescription')}
            </FieldLabel>
            <Textarea
              id="organization-description"
              rows={2}
              maxLength={ORG_DESCRIPTION_MAX}
              value={description}
              onChange={(e) => {
                setDescription(e.target.value)
              }}
            />
          </Field>
          <OrgDesignPicker
            banner={banner}
            accent={accent}
            onBanner={setBanner}
            onAccent={setAccent}
          />
          {designError ? (
            <Alert variant="destructive">
              <AlertDescription>{designError}</AlertDescription>
            </Alert>
          ) : null}
          {createOrganization.isError ? (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertDescription>
                {createOrganization.error.message}
              </AlertDescription>
            </Alert>
          ) : null}

          <ModalFooter
            status={<WhyDisabled reasons={[name.trim() === '' && 'name']} />}
          >
            <Button
              type="submit"
              disabled={
                createOrganization.isPending || saving || name.trim() === ''
              }
            >
              {createOrganization.isPending || saving
                ? t('organizationDetail.creating')
                : t('organizationDetail.create')}
            </Button>
          </ModalFooter>
        </form>
      </div>
    </ModalShell>
  )
}
