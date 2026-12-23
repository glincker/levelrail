import { describe, expect, it } from 'vitest'
import { buildSnapshotSvg, snapshotFileName } from './canvasSnapshot'

describe('canvasSnapshot', () => {
  it('serializes a layer with a viewBox and inlined colors', async () => {
    const layer = document.createElement('div')
    layer.style.color = 'navy'
    layer.innerHTML = '<span style="background-color: tomato">api</span>'
    document.body.appendChild(layer)
    const svg = await buildSnapshotSvg(layer, { width: 640, height: 360 })
    expect(svg).toContain('viewBox="0 0 640 360"')
    expect(svg).toContain(getComputedStyle(layer).color)
    expect(svg).toContain(
      getComputedStyle(layer.querySelector('span')!).backgroundColor,
    )
    layer.remove()
  })

  it('drops cross origin images silently', async () => {
    const layer = document.createElement('div')
    const pic = document.createElement('img')
    pic.setAttribute('src', 'https://other.example/pic')
    layer.appendChild(pic)
    const svg = await buildSnapshotSvg(layer, { width: 10, height: 10 })
    expect(svg).not.toContain('other.example')
  })

  it('uses the first opaque ancestor color as the backdrop', async () => {
    const page = document.createElement('div')
    page.style.backgroundColor = 'black'
    const layer = document.createElement('div')
    layer.style.backgroundColor = 'rgba(200, 200, 200, 0.5)'
    page.appendChild(layer)
    document.body.appendChild(page)
    const svg = await buildSnapshotSvg(layer, { width: 10, height: 10 })
    const opaque = getComputedStyle(page).backgroundColor
    expect(svg).toContain(`background-color:${opaque};width:10px`)
    page.remove()
  })

  it('copies only visual properties and skips inherited repeats', async () => {
    const layer = document.createElement('div')
    layer.style.color = 'navy'
    layer.innerHTML = '<span>a</span><span>b</span>'
    document.body.appendChild(layer)
    const svg = await buildSnapshotSvg(layer, { width: 10, height: 10 })
    expect(svg).not.toContain('animation-')
    expect(svg).not.toContain('pointer-events')
    const navy = getComputedStyle(layer).color
    expect(
      svg.split(`;color:${navy}`).length + svg.split(`"color:${navy}`).length,
    ).toBe(3)
    layer.remove()
  })

  it('keeps size limits and drops outlines so layout and rings match the file', async () => {
    const layer = document.createElement('div')
    layer.innerHTML =
      '<span style="min-width: 0px; max-width: 80px; outline: 2px solid red">api</span>'
    document.body.appendChild(layer)
    const svg = await buildSnapshotSvg(layer, { width: 10, height: 10 })
    expect(svg).toContain('min-width:0px')
    expect(svg).toContain('max-width:80px')
    expect(svg).toContain('outline:none')
    expect(svg).not.toContain('solid red')
    layer.remove()
  })

  it('keeps zero border widths so solid styles do not turn into medium borders', async () => {
    const layer = document.createElement('div')
    layer.innerHTML = '<span style="border: 0px solid red">api</span>'
    document.body.appendChild(layer)
    const svg = await buildSnapshotSvg(layer, { width: 10, height: 10 })
    expect(svg).toContain('border-top-width:0px')
    layer.remove()
  })

  it('names the file with project and date', () => {
    const d = new Date('2026-12-18T10:00:00Z')
    expect(snapshotFileName('shop', 'png', d)).toBe('shop-map-2026-12-18.png')
  })
})
