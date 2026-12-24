import { Alert } from '@/components/ui/alert'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { CommandBlock } from '@/components/ui/code-block'
import { ModalFooter } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { CreateFlowHeader, CreateFlowSteps } from './CreateFlowKit'
import { TOKEN_STEPS } from './tokenCreateSteps'
import type { CreateTokenResponse } from '../types/token'

// Shows a freshly minted token exactly once. The plaintext is never cached
// (the create mutation invalidates the list instead of storing the
// response), so closing the surrounding dialog is what discards it.
export function TokenCreatedView({
  created,
  onDone,
}: {
  created: CreateTokenResponse
  onDone: () => void
}) {
  return (
    <>
      <CreateFlowHeader
        title="Token created"
        description={<>&ldquo;{created.name}&rdquo; is ready to use.</>}
      />
      <CreateFlowSteps steps={TOKEN_STEPS} currentIndex={1} />
      <Alert variant="warning" className="flex items-start gap-2">
        <TriangleAlertGlassIcon className="mt-0.5 size-6 shrink-0 text-tone-warning" />
        <p className="text-sm">
          Copy this token now. It will not be shown again.
        </p>
      </Alert>
      <CommandBlock code={created.token} prompt={false} wrap />
      <ModalFooter>
        <Button type="button" onClick={onDone}>
          Done
        </Button>
      </ModalFooter>
    </>
  )
}
