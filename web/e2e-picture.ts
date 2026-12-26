// The static host of the end-to-end tests of web/shell and web/discover: its pictures are stored as docs/contract.md
// says, encrypted, each with a key of its own.
import { createCipheriv, createHash, randomBytes } from 'node:crypto'

const key = (path: string) => createHash('md5').update(path).digest()

// What the API gives for a picture of this size.
export const picture = (name: string, width: number, height: number) => {
  const path = `/${name}/${width}x${height}.bin`
  return `https://static.test${path}#${key(path).toString('hex')}`
}

// What the CDN gives for its path: a GIF of that size with one dot, which browsers show whatever type they are told.
export function stored(path: string) {
  const [width, height] = path.match(/\d+(?=x)|\d+(?=\.bin$)/g)!.map(Number)
  const gif = Buffer.concat([
    Buffer.from('GIF89a'), Buffer.from(Uint16Array.of(width, height).buffer),
    Buffer.from('80000088aaaa000000' + '2c00000000010001000002024401003b', 'hex'),
  ])
  const nonce = randomBytes(12), aes = createCipheriv('aes-128-gcm', key(path), nonce)
  return {
    contentType: 'application/octet-stream', headers: { 'Access-Control-Allow-Origin': '*' },
    body: Buffer.concat([nonce, aes.update(gif), aes.final(), aes.getAuthTag()]),
  }
}
