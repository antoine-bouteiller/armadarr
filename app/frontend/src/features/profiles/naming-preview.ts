const sample = {
  absolute: '14',
  'air-date': '2024-03-12',
  'custom formats': '',
  'edition tags': '',
  episode: '2',
  'episode cleantitle': 'The Second Episode',
  imdbid: 'tt1234567',
  'mediainfo 3d': '',
  'mediainfo audiochannels': '5.1',
  'mediainfo audiocodec': 'EAC3',
  'mediainfo audiolanguages': '',
  'mediainfo videobitdepth': '10',
  'mediainfo videocodec': 'x264',
  'mediainfo videodynamicrangetype': '',
  'movie cleantitle': 'Example Movie',
  'quality full': 'WEBDL-1080p',
  'release group': 'GROUP',
  'release year': '2024',
  season: '1',
  'series cleantitlewithoutyear': 'Example Series',
  'series cleantitleyear': 'Example Series 2024',
  'series year': '2024',
  tmdbid: '12345',
}

// A sample only; imports use real media values and the server's filename renderer.
export const namingPreview = (template: string, slot: string): string | undefined => {
  const values = new Map(Object.entries(sample))
  values.set('original title', slot === 'movie' ? 'Example.Movie.2024.1080p.WEB-DL-GROUP' : 'Example.Series.S01E02.1080p.WEB-DL-GROUP')
  let supported = true
  const token = (expression: string) => {
    const match = /^(?<prefix>[\s[.(-]*)(?<name>[a-z][a-z0-9 ._-]*?)(?::(?<format>\d+))?(?<suffix>[\s\])]*?)$/i.exec(expression)
    const { format, name = '', prefix = '', suffix = '' } = match?.groups ?? {}
    const key = name.replaceAll(/[._]/g, ' ').toLowerCase()
    let value = values.get(key)
    if (value === undefined) {
      supported = false
      return ''
    }
    if (value === '') {
      return ''
    }
    if (format !== undefined) {
      value = /^0+$/.test(format) ? value.padStart(format.length, '0') : value.slice(0, Number(format))
    }
    let separator = ' '
    if (name.includes('.')) {
      separator = '.'
    } else if (name.includes('_')) {
      separator = '_'
    }
    return prefix + value.replaceAll(' ', separator) + suffix
  }
  const preview = template.replaceAll(
    /\{(?:(?<prefix>[^{}]*)\{(?<inner>[^{}]+)\}(?<suffix>[^{}]*)|(?<simple>[^{}]+))\}/g,
    (_match, prefix, inner, suffix, simple) => {
      if (inner === undefined) {
        return token(simple)
      }
      const value = token(inner)
      return value === '' ? '' : `{${prefix}${value}${suffix}}`
    }
  )
  const name = preview.replaceAll(/\s+/g, ' ').trim()
  return supported && name !== '' ? name + (slot === 'season' ? '' : '.mp4') : undefined
}
