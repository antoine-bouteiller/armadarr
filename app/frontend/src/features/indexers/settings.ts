// The cat-id picker in Prowlarr's Nyaa.si definition, not its capability labels.
export const nyaaCategories = [
  { label: 'All categories', value: '0_0' },
  { label: 'Anime', value: '1_0' },
  { label: 'Anime - Anime Music Video', value: '1_1' },
  { label: 'Anime - English-translated', value: '1_2' },
  { label: 'Anime - Non-English-translated', value: '1_3' },
  { label: 'Anime - Raw', value: '1_4' },
  { label: 'Audio', value: '2_0' },
  { label: 'Audio - Lossless', value: '2_1' },
  { label: 'Audio - Lossy', value: '2_2' },
  { label: 'Literature', value: '3_0' },
  { label: 'Literature - English-translated', value: '3_1' },
  { label: 'Literature - Non-English-translated', value: '3_2' },
  { label: 'Literature - Lossy', value: '3_3' },
  { label: 'Live Action', value: '4_0' },
  { label: 'Live Action - English', value: '4_1' },
  { label: 'Live Action - Idol/PV', value: '4_2' },
  { label: 'Live Action - Non-English', value: '4_3' },
  { label: 'Live Action - Raw', value: '4_4' },
  { label: 'Pictures', value: '5_0' },
  { label: 'Pictures - Graphics', value: '5_1' },
  { label: 'Pictures - Photos', value: '5_2' },
  { label: 'Software', value: '6_0' },
  { label: 'Software - Applications', value: '6_1' },
  { label: 'Software - Games', value: '6_2' },
]

export const nyaaFilters = [
  { label: 'None', value: '0' },
  { label: 'No remakes', value: '1' },
  { label: 'Trusted only', value: '2' },
]

export const urlError = (value: string, feed: boolean) => {
  const url = URL.parse(value)
  const authority = /^https?:\/\/(?<authority>[^/?#]+)/i.exec(value)?.groups?.['authority']
  if (!authority || authority.includes('\\') || !url?.hostname) {
    return 'Enter an absolute HTTP or HTTPS URL.'
  }
  if (value.includes('#')) {
    return 'Enter the URL without a fragment.'
  }
  // Go rejects raw ASCII controls instead of normalizing them.
  // eslint-disable-next-line no-control-regex
  const hasControls = /[\x00-\x1F\x7F]/.test(value)
  // Unlike the browser, Go's URL parser rejects malformed escapes and unescaped query semicolons.
  if (hasControls || /%(?![\da-f]{2})/i.test(value) || url.search.includes(';')) {
    return 'Enter a valid HTTP or HTTPS URL.'
  }
  if (authority.includes('@') || [...url.searchParams.keys()].some((key) => /^(?:apikey|passkey)$/iu.test(key))) {
    return feed ? 'Enter the feed URL without credentials. Use the API key field instead.' : 'Enter the URL without credentials.'
  }
  return undefined
}
