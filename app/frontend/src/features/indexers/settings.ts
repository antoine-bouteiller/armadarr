import { m } from '@/lib/paraglide/messages'

// The cat-id picker in Prowlarr's Nyaa.si definition, not its capability labels.
export const nyaaCategories = () => [
  { label: m.indexers_all_categories(), value: '0_0' },
  { label: m.indexers_nyaa_anime(), value: '1_0' },
  { label: m.indexers_nyaa_anime_amv(), value: '1_1' },
  { label: m.indexers_nyaa_anime_english(), value: '1_2' },
  { label: m.indexers_nyaa_anime_non_english(), value: '1_3' },
  { label: m.indexers_nyaa_anime_raw(), value: '1_4' },
  { label: m.indexers_nyaa_audio(), value: '2_0' },
  { label: m.indexers_nyaa_audio_lossless(), value: '2_1' },
  { label: m.indexers_nyaa_audio_lossy(), value: '2_2' },
  { label: m.indexers_nyaa_literature(), value: '3_0' },
  { label: m.indexers_nyaa_literature_english(), value: '3_1' },
  { label: m.indexers_nyaa_literature_non_english(), value: '3_2' },
  { label: m.indexers_nyaa_literature_lossy(), value: '3_3' },
  { label: m.indexers_nyaa_live_action(), value: '4_0' },
  { label: m.indexers_nyaa_live_action_english(), value: '4_1' },
  { label: m.indexers_nyaa_live_action_idol(), value: '4_2' },
  { label: m.indexers_nyaa_live_action_non_english(), value: '4_3' },
  { label: m.indexers_nyaa_live_action_raw(), value: '4_4' },
  { label: m.indexers_nyaa_pictures(), value: '5_0' },
  { label: m.indexers_nyaa_pictures_graphics(), value: '5_1' },
  { label: m.indexers_nyaa_pictures_photos(), value: '5_2' },
  { label: m.indexers_nyaa_software(), value: '6_0' },
  { label: m.indexers_nyaa_software_applications(), value: '6_1' },
  { label: m.indexers_nyaa_software_games(), value: '6_2' },
]

export const nyaaFilters = () => [
  { label: m.indexers_filter_none(), value: '0' },
  { label: m.indexers_filter_no_remakes(), value: '1' },
  { label: m.indexers_filter_trusted_only(), value: '2' },
]

export const urlError = (value: string, feed: boolean) => {
  const url = URL.parse(value)
  const authority = /^https?:\/\/(?<authority>[^/?#]+)/i.exec(value)?.groups?.['authority']
  if (!authority || authority.includes('\\') || !url?.hostname) {
    return m.indexers_url_absolute()
  }
  if (value.includes('#')) {
    return m.indexers_url_fragment()
  }
  // Go rejects raw ASCII controls instead of normalizing them.
  // eslint-disable-next-line no-control-regex
  const hasControls = /[\x00-\x1F\x7F]/.test(value)
  // Unlike the browser, Go's URL parser rejects malformed escapes and unescaped query semicolons.
  if (hasControls || /%(?![\da-f]{2})/i.test(value) || url.search.includes(';')) {
    return m.indexers_url_invalid()
  }
  if (authority.includes('@') || [...url.searchParams.keys()].some((key) => /^(?:apikey|passkey)$/iu.test(key))) {
    return feed ? m.indexers_url_credentials_feed() : m.indexers_url_credentials()
  }
  return undefined
}
