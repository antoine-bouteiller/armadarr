import type { LibrarySubtitleFile, MediaTrack } from '@/gen/armadarr/v1/library_pb'
import { languageName as localeLanguageName } from '@/lib/i18n/format'
import { m } from '@/lib/paraglide/messages'

const codecs = new Map([
  ['aac', 'AAC'],
  ['ac3', 'Dolby Digital'],
  ['av1', 'AV1'],
  ['dts', 'DTS'],
  ['eac3', 'Dolby Digital Plus'],
  ['flac', 'FLAC'],
  ['h264', 'H.264'],
  ['hevc', 'HEVC'],
  ['mp3', 'MP3'],
  ['mpeg2video', 'MPEG-2'],
  ['opus', 'Opus'],
  ['truehd', 'TrueHD'],
  ['vc1', 'VC-1'],
  ['vp9', 'VP9'],
])

const codecLabel = (codec: string) => codecs.get(codec) ?? codec.toUpperCase()

// Ffprobe reports the demuxer, which reads a whole family of formats.
const containers = new Map([
  ['matroska,webm', 'MKV'],
  ['mov,mp4,m4a,3gp,3g2,mj2', 'MP4'],
])

export const containerLabel = (container: string) => containers.get(container) ?? container

/** The name of an ISO 639 code in the current locale, or the code itself when it has no name. */
export const languageName = (code: string) => (code === '' ? m.library_unknown_language() : localeLanguageName(code))

const hdrOf = (track: MediaTrack) => {
  const formats = [
    track.dolbyVisionProfile > 0 ? m.library_dolby_vision_profile({ profile: track.dolbyVisionProfile }) : '',
    track.hdr10Plus ? 'HDR10+' : '',
    // HDR10+ carries HDR10's transfer function, so it is not listed twice.
    track.colorTransfer === 'smpte2084' && !track.hdr10Plus ? 'HDR10' : '',
    track.colorTransfer === 'arib-std-b67' ? 'HLG' : '',
    track.stereo3d ? '3D' : '',
  ]
  return formats.filter((format) => format !== '')
}

/** One line for a video or audio track. */
export const trackText = (track: MediaTrack) => {
  const parts =
    track.kind === 'video'
      ? [
          codecLabel(track.codec),
          track.width > 0 && track.height > 0 ? `${track.width}×${track.height}` : '',
          track.bitDepth > 0 ? m.library_bit_depth({ depth: track.bitDepth }) : '',
          ...hdrOf(track),
        ]
      : [
          // A profile that already names the codec, such as "DTS-HD MA", replaces its label.
          track.profile.toLowerCase().includes(codecLabel(track.codec).toLowerCase())
            ? track.profile
            : [codecLabel(track.codec), track.profile].filter(Boolean).join(' · '),
          track.channelLayout,
          languageName(track.language),
        ]
  return parts.filter((part) => part !== '').join(' · ')
}

const flagsOf = ({ forced, hearingImpaired }: Pick<MediaTrack, 'forced' | 'hearingImpaired'>) => [
  forced ? m.library_flag_forced() : '',
  hearingImpaired ? m.library_flag_sdh() : '',
]

export const trackFlags = (track: Pick<MediaTrack, 'default' | 'forced' | 'hearingImpaired'>) =>
  [track.default ? m.library_flag_default() : '', ...flagsOf(track)].filter((flag) => flag !== '')

const subtitleCodecs = new Map([
  ['ass', 'ASS'],
  ['dvb_subtitle', 'DVB'],
  ['dvd_subtitle', 'VobSub'],
  ['hdmv_pgs_subtitle', 'PGS'],
  ['mov_text', 'Timed Text'],
  ['ssa', 'SSA'],
  ['subrip', 'SubRip'],
  ['webvtt', 'WebVTT'],
])

const subtitleExtensions = new Map([
  ['ass', 'ASS'],
  ['srt', 'SubRip'],
  ['ssa', 'SSA'],
  ['sup', 'PGS'],
  ['vtt', 'WebVTT'],
])

const origins = new Map([
  ['extracted', () => m.library_origin_extracted()],
  ['provider', () => m.library_origin_downloaded()],
  ['translated', () => m.library_origin_translated()],
])

export const subtitleVerdict = (verdict: string) => {
  switch (verdict) {
    case 'inconclusive': {
      return m.subtitles_unverified()
    }
    case 'invalid': {
      return m.subtitles_invalid()
    }
    case 'passed': {
      return m.subtitles_passed()
    }
    default: {
      return ''
    }
  }
}

export interface SubtitleRow {
  embedded: boolean
  file?: LibrarySubtitleFile
  flags: string[]
  format: string
  language: string
  /** Where an external file came from, when it did not come from disk. */
  origin: string
}

export const embeddedSubtitle = (track: MediaTrack): SubtitleRow => ({
  embedded: true,
  flags: flagsOf(track).filter((flag) => flag !== ''),
  format: subtitleCodecs.get(track.codec) ?? track.codec.toUpperCase(),
  language: languageName(track.language),
  origin: '',
})

/** Only the delete confirmation names the sidecar. */
export const externalSubtitle = (file: LibrarySubtitleFile): SubtitleRow => {
  const extension = file.path.slice(file.path.lastIndexOf('.') + 1).toLowerCase()
  return {
    embedded: false,
    file,
    flags: [...flagsOf(file), subtitleVerdict(file.verdict)].filter((flag) => flag !== ''),
    format: subtitleExtensions.get(extension) ?? extension.toUpperCase(),
    language: languageName(file.language),
    // `external` is a file found on disk, which the External tag already says.
    origin: origins.get(file.origin)?.() ?? (file.origin === 'external' ? '' : file.origin),
  }
}
