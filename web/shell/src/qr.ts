import encodeQR from 'qr'
import decodeQR from 'qr/decode.js'

// The code as one SVG path, a square per dark cell: templates may not render HTML, so no ready-made <svg>.
export function qrPath(text: string): { size: number; path: string } {
  const rows = encodeQR(text, 'raw', { border: 4 })
  const path = rows.flatMap((row, y) => row.map((dark, x) => (dark ? `M${x} ${y}h1v1h-1z` : ''))).join('')
  return { size: rows.length, path }
}

// Reads a QR code out of any picture: a whole screenshot, or a photo of another phone's screen. Throws when
// there is none. Scaled down first: a 12 megapixel photo is slower to read, and more often not read at all.
const LONG_SIDE = 1600
export async function readQr(file: Blob): Promise<string> {
  const picture = await createImageBitmap(file)
  const scale = Math.min(1, LONG_SIDE / Math.max(picture.width, picture.height))
  const canvas = document.createElement('canvas')
  canvas.width = Math.round(picture.width * scale)
  canvas.height = Math.round(picture.height * scale)
  const context = canvas.getContext('2d')!
  context.drawImage(picture, 0, 0, canvas.width, canvas.height)
  return decodeQR(context.getImageData(0, 0, canvas.width, canvas.height), { effort: Infinity, timeLimit: 3000 })
}
