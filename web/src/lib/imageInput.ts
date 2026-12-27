const PULL_COMMAND = /^(?:\$\s*)?docker\s+(?:image\s+)?pull\s+(.+)$/
const HUB_PAGE =
  /^(?:https?:\/\/)?hub\.docker\.com\/(?:_\/([^/?#]+)|r\/([^/?#]+\/[^/?#]+))(?:[/?#].*)?$/

// Turns a pasted pull command or Docker Hub page address into an image
// reference. Anything else is returned untouched.
export function normalizeImageInput(raw: string): string {
  const value = raw.trim()
  const args = PULL_COMMAND.exec(value)?.[1]
  if (args !== undefined) {
    const words = args.split(/\s+/)
    for (let i = 0; i < words.length; i++) {
      const word = words[i] ?? ''
      if (word === '--platform') i++
      else if (!word.startsWith('-')) return word
    }
    return raw
  }
  const page = HUB_PAGE.exec(value)
  return page?.[1] ?? page?.[2] ?? raw
}

// ref: 885b3587006f
