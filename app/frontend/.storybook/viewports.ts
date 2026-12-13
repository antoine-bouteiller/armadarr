import type { ViewportGlobals, ViewportMap } from 'storybook/viewport'

export const viewports = {
  desktop: { name: 'Desktop', styles: { height: '900px', width: '1280px' }, type: 'desktop' },
  phone: { name: 'Phone', styles: { height: '844px', width: '390px' }, type: 'mobile' },
  tablet: { name: 'Tablet', styles: { height: '900px', width: '768px' }, type: 'tablet' },
  wide: { name: 'Wide desktop', styles: { height: '900px', width: '1440px' }, type: 'desktop' },
} satisfies ViewportMap

type ViewportName = keyof typeof viewports

/** Story `globals` that render the story, and its play function, at that viewport. */
const at = (name: ViewportName): ViewportGlobals => ({ viewport: { value: name } })

export const desktop = at('desktop')
export const phone = at('phone')

export const widthOf = (name: ViewportName) => Number.parseInt(viewports[name].styles.width, 10)
