import { EmailProvidersCard } from '../email/EmailProvidersCard'
import { EmailSenderCard } from '../email/EmailSenderCard'
import { useEmailSettings } from '../../queries/emailSettings'

export default function EmailStep() {
  const { data } = useEmailSettings()
  // The provider panel links to the sender field, so it must be on this step.
  // Escape must not reach the flow's modal, which would close it and drop typed input.
  return (
    <div
      className="space-y-3"
      onKeyDown={(e) => {
        if (e.key === 'Escape') e.stopPropagation()
      }}
    >
      <EmailProvidersCard
        sharedFrom={data.from_address ?? ''}
        sesRegions={data.ses_regions ?? []}
      />
      <EmailSenderCard settings={data} />
    </div>
  )
}

// ref: 491e98643947
