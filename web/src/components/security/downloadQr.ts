import { downloadContent } from '../../lib/download'

/** Saves a drawn QR as a standalone SVG; theme classes are inlined since the file has no stylesheet. */
export function downloadQrSvg(svg: SVGSVGElement, fileName: string): void {
  const copy = svg.cloneNode(true) as SVGSVGElement
  const source = [...svg.querySelectorAll('*')]
  copy.querySelectorAll('*').forEach((el, i) => {
    const from = source[i]
    if (!from || el.tagName === 'image') return
    el.setAttribute('fill', getComputedStyle(from).fill)
    el.removeAttribute('class')
  })
  copy.setAttribute('xmlns', 'http://www.w3.org/2000/svg')
  copy.setAttribute('width', '1024')
  copy.setAttribute('height', '1024')
  downloadContent(
    fileName,
    new XMLSerializer().serializeToString(copy),
    'image/svg+xml',
  )
}

// ref: 18382e434abc
