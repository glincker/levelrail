import { lazy, Suspense, useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import { useInstaboxAccounts } from '../../queries/instabox'

const SandboxTryDialog = lazy(() => import('./SandboxTryDialog'))

// The reference goes into a shell command, so only plain characters pass, and
// "@" only as a digest so registry credentials never leave the server.
const PLAIN_IMAGE = /^[a-zA-Z0-9][a-zA-Z0-9._/:-]*(@sha256:[a-fA-F0-9]{64})?$/

function Entry({ image }: { image: string }) {
  const t = useUntypedNamespaceT('sandboxEntry')
  const accounts = useInstaboxAccounts()
  const [open, setOpen] = useState(false)
  if (!accounts.data?.length) return null
  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="xs"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('try')}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <SandboxTryDialog
            command={`docker run --rm ${image}`}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}

/** Offers to try an image in a box, only once a sandbox account is connected. */
export function TryInSandbox({ image }: { image: string }) {
  return PLAIN_IMAGE.test(image) ? <Entry image={image} /> : null
}

// ref: d6caaae5b3fd
