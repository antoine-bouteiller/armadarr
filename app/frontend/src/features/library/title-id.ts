const int32Max = 2 ** 31 - 1

/** The id a `/movies/<id>` or `/series/<id>` path names, or nothing for a segment that is not a positive 32-bit integer. */
export const parseTitleId = (segment: string) => {
  const id = /^[1-9]\d*$/.test(segment) ? Number(segment) : undefined
  return id !== undefined && id <= int32Max ? id : undefined
}
