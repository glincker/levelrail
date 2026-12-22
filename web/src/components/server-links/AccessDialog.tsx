import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { FieldError } from '@/components/ui/field'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  useSetServerLinkGrants,
  type ServerLink,
} from '../../queries/serverLinks'
import { ProjectGrants } from './ProjectGrants'
import { readableProjects, withReadableProjects } from './serverLinksModel'
import { shownError, useStepUp } from './useStepUp'

export function AccessDialog({
  link,
  onClose,
}: Readonly<{ link: ServerLink; onClose: () => void }>) {
  const { t } = useTranslation('serverLinks')
  const save = useSetServerLinkGrants(link.id)
  const stepUp = useStepUp()
  const [projects, setProjects] = useState(() => readableProjects(link.grants))
  const error = shownError(save.error)

  const send = () => {
    save.mutate(withReadableProjects(link.grants, projects), {
      onSuccess: onClose,
      onError: stepUp.onError(send),
    })
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('access.title', { name: link.name })}
    >
      <div className="space-y-3">
        <ProjectGrants selected={projects} onChange={setProjects} />
        {error ? <FieldError>{error}</FieldError> : null}
      </div>
      <ModalFooter>
        <Button type="button" variant="ghost" onClick={onClose}>
          {t('cancel')}
        </Button>
        <Button type="button" disabled={save.isPending} onClick={send}>
          {t('access.save')}
        </Button>
      </ModalFooter>
      {stepUp.dialog}
    </ModalShell>
  )
}

// ref: 65d590eb6d42
