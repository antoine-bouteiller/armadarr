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
  if (!/^https?:\/\//i.test(value) || !url?.hostname) {
    return 'Enter an absolute HTTP or HTTPS URL.'
  }
  if (url.username || url.password || (feed && [...url.searchParams.keys()].some((key) => key.toLowerCase() === 'apikey'))) {
    return feed ? 'Enter the feed URL without credentials. Use the API key field instead.' : 'Enter the URL without credentials.'
  }
  return undefined
}
