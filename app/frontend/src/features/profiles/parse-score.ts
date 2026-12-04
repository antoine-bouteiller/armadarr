const wholeNumber = /^-?\d+$/

/** An empty text is no override. A score is a whole number that fits an int32. */
export const parseScore = (text: string): { ok: false } | { ok: true; value: number | undefined } => {
  const trimmed = text.trim()
  if (trimmed === '') {
    return { ok: true, value: undefined }
  }
  const value = Number(trimmed)
  return wholeNumber.test(trimmed) && value >= -2_147_483_648 && value <= 2_147_483_647 ? { ok: true, value } : { ok: false }
}
