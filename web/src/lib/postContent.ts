const IMAGE_PATH_PATTERN = /\.(?:avif|gif|jpe?g|png|webp)$/iu

export function isImageUrl(value: string): boolean {
  if (!value || value !== value.trim() || /\s/u.test(value)) return false

  try {
    const url = new URL(value)
    if (url.protocol !== 'https:' && url.protocol !== 'http:') return false
    if (!url.hostname || url.username || url.password) return false

    return IMAGE_PATH_PATTERN.test(url.pathname)
  } catch {
    return false
  }
}
