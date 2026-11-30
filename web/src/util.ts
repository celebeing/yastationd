// What the pages share that is neither the API nor a component.

/** errText is an error as a line for the user: its message, or the thing itself as text. */
export function errText(e: unknown): string {
  return (e as { message?: string } | null)?.message || String(e)
}

/** plural: "1 pack", "3 packs" (or the given plural form). */
export const plural = (n: number, one: string, many = one + 's') => `${n} ${n === 1 ? one : many}`

/** saveBlob hands the browser a file to save under name. */
export function saveBlob(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 10000)
}
