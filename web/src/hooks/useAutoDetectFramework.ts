import { useEffect, useRef, useState } from 'react'
import {
  useDetectFramework,
  type DetectFrameworkResult,
} from '../queries/buildDetect'

// How long a repo URL/ref pair must sit unchanged before firing
// POST /api/v1/build/detect: Repository URL/Branch stay directly
// editable after a GitRepoSourcePicker pick, so without a debounce
// every keystroke of a hand-edit would fire its own request.
const DETECT_DEBOUNCE_MS = 500

// useAutoDetectFramework fires POST /api/v1/build/detect once repoUrl
// and ref have both settled (DETECT_DEBOUNCE_MS of no further change),
// keyed on that exact pair so switching back to a combination already
// checked this session doesn't re-fire. Not tied to a "Load branches"
// button: a caller who already knows their branch (skipping that picker
// entirely) still gets a detection result. Extracted out of
// GitBuildSourceFields.tsx so that component stays under this repo's
// per-file line budget.
export function useAutoDetectFramework({
  enabled,
  repoUrl,
  ref,
  buildType,
  onDetected,
}: {
  /** false for buildType "image": nothing to detect against. */
  enabled: boolean
  repoUrl: string
  ref: string
  /** Selected build; Dockerfile ports only apply to a Dockerfile build. */
  buildType?: string
  /** Called every time detection settles (success or "nothing
   *  detected"), or with null once the last checked repoUrl/ref pair
   *  no longer applies. */
  onDetected: (result: DetectFrameworkResult | null) => void
}) {
  const detectMutation = useDetectFramework()
  const detectedForRef = useRef<string | null>(null)
  // A slow answer for a pair the user has since left must not apply.
  const latestKeyRef = useRef<string | null>(null)

  useEffect(() => {
    if (!enabled || !repoUrl || !ref) {
      detectedForRef.current = null
      latestKeyRef.current = null
      onDetected(null)
      return
    }
    const key = `${repoUrl}@${ref}#${buildType ?? ''}`
    latestKeyRef.current = key
    if (detectedForRef.current === key) return
    if (detectedForRef.current !== null) {
      detectedForRef.current = null
      onDetected(null)
    }

    const timer = setTimeout(() => {
      detectedForRef.current = key
      detectMutation.mutate(
        { repoUrl, ref, buildType },
        {
          onSuccess: (result) => {
            if (latestKeyRef.current !== key) return
            onDetected(result)
          },
          onError: () => {
            // Detection is a pre-flight nicety, never a blocker: a failed
            // call (network hiccup, unusual repo) just leaves the manual
            // build-type picker exactly as it already was.
            if (latestKeyRef.current !== key) return
            onDetected(null)
          },
        },
      )
    }, DETECT_DEBOUNCE_MS)
    return () => {
      clearTimeout(timer)
    }
    // onDetected is a fresh closure every render on the caller's side
    // but is only ever invoked from inside this effect's own mutate
    // callbacks, so it doesn't need to be a dependency for this effect
    // to stay correct.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [enabled, repoUrl, ref, buildType])

  return { isPending: detectMutation.isPending, result: detectMutation.data }
}

export interface DetectedPort {
  value: string
  source: string | undefined
}

// Fills the port from detection, only while the field is empty or still
// holds an earlier detected value, so a typed port is never replaced.
export function useDetectedPort({
  getPort,
  setPort,
}: {
  getPort: () => unknown
  setPort: (value: string) => void
}) {
  const [detectedPort, setDetectedPort] = useState<DetectedPort | null>(null)
  const filledRef = useRef<DetectedPort | null>(null)

  function remember(next: DetectedPort | null) {
    filledRef.current = next
    setDetectedPort(next)
  }

  function applyDetected(result: DetectFrameworkResult | null) {
    const raw = getPort()
    const current =
      typeof raw === 'string' || typeof raw === 'number' ? String(raw) : ''
    if (current !== '' && current !== filledRef.current?.value) {
      remember(null)
      return
    }
    if (result?.port) {
      const value = String(result.port)
      setPort(value)
      remember({ value, source: result.portSource })
      return
    }
    if (filledRef.current) {
      setPort('')
      remember(null)
    }
  }

  return {
    detectedPort,
    applyDetected,
    /** The port is now the user's own, typed or picked. */
    releasePort: () => {
      remember(null)
    },
  }
}
