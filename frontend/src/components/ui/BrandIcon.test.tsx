import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { BrandIcon, PlanMark } from './BrandIcon'

describe('BrandIcon', () => {
  it('renders the inlined Garmin and Strava brand paths', () => {
    const garmin = renderToStaticMarkup(<BrandIcon brand="garmin" />)
    const strava = renderToStaticMarkup(<BrandIcon brand="strava" />)
    expect(garmin).toContain('<svg')
    expect(garmin).toContain('M6.265')
    expect(strava).toContain('M15.387')
    expect(garmin).not.toBe(strava)
  })

  it('uses a wordmark for COROS instead of a generic icon', () => {
    const html = renderToStaticMarkup(<BrandIcon brand="coros" />)
    expect(html).toContain('COROS')
    expect(html).not.toContain('<svg')
  })

  it('renders the strategy mark as a decorative SVG', () => {
    expect(renderToStaticMarkup(<PlanMark />)).toContain('aria-hidden="true"')
  })
})
