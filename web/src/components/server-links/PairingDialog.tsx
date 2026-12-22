import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { FieldError } from '@/components/ui/field'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  isPairingNotReady,
  useConfirmServerLink,
  useServerLinkPairing,
  type ServerLink,
} from '../../queries/serverLinks'
import { ProjectGrants } from './ProjectGrants'
import { withReadableProjects } from './serverLinksModel'
import { shownError, useStepUp } from './useStepUp'

export function PairingDialog({
  link,
  onClose,
}: Readonly<{ link: Pick<ServerLink, 'id'>; onClose: () => void }>) {
  const { t } = useTranslation('serverLinks')
  const matchId = useId()
  const pairing = useServerLinkPairing(link.id)
  const confirm = useConfirmServerLink(link.id)
  const stepUp = useStepUp()
  const [matches, setMatches] = useState(false)
  const [projects, setProjects] = useState<string[]>([])
  const data = pairing.data
  const error = shownError(confirm.error)

  const send = () => {
    if (!data) return
    confirm.mutate(
      { phrase: data.phrase, grants: withReadableProjects([], projects) },
      { onSuccess: onClose, onError: stepUp.onError(send) },
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('pairing.title')}
      subtitle={t('pairing.subtitle')}
    >
      {data ? (
        <div className="space-y-4">
          <ol
            aria-label={t('pairing.phrase')}
            className="flex flex-wrap justify-center gap-2 rounded-lg bg-muted p-4"
          >
            {data.phrase.split(/\s+/).map((word, i) => (
              <li
                key={i}
                className="rounded-md bg-card px-3 py-1.5 font-mono text-lg font-semibold shadow-(--glinr-elev-1)"
              >
                {word}
              </li>
            ))}
          </ol>
          <p className="text-xs break-all text-muted-foreground">
            {t('pairing.peer', { name: data.peer_name })}{' '}
            <span className="font-mono">{data.peer_fingerprint}</span>
          </p>
          <ProjectGrants selected={projects} onChange={setProjects} />
          <div className="flex items-start gap-2">
            <Checkbox
              id={matchId}
              checked={matches}
              onCheckedChange={(on) => setMatches(on === true)}
            />
            <label htmlFor={matchId} className="text-sm">
              {t('pairing.matches')}
            </label>
          </div>
          {error ? <FieldError>{error}</FieldError> : null}
        </div>
      ) : (
        <p role="status" className="text-sm text-muted-foreground">
          {isPairingNotReady(pairing.error)
            ? t('pairing.waiting')
            : (pairing.error?.message ?? t('loading'))}
        </p>
      )}
      <ModalFooter status={data ? t('pairing.mismatch') : null}>
        <Button type="button" variant="ghost" onClick={onClose}>
          {t('close')}
        </Button>
        <Button
          type="button"
          disabled={!data || !matches || confirm.isPending}
          onClick={send}
        >
          {t('pairing.confirm')}
        </Button>
      </ModalFooter>
      {stepUp.dialog}
    </ModalShell>
  )
}

// ref: 026835a9ed98
