import { createECDH, createPrivateKey, hkdfSync, sign } from 'node:crypto'
import { readFileSync } from 'node:fs'

// The sample both sides are held to: internal/sign checks the same file against the Go code.
export const vector = JSON.parse(readFileSync(new URL('list-vector.json', import.meta.url), 'utf8')) as { master: string; key: string; list: string }

function pair(master: string) {
  const d = Buffer.from(hkdfSync('sha256', Buffer.from(master, 'hex'), '', 'domains', 32))
  const ecdh = createECDH('prime256v1')
  ecdh.setPrivateKey(d)
  return { d, point: ecdh.getPublicKey() }
}
export const publicKey = (master: string) => pair(master).point.toString('base64url')

// The domain list as the API service signs it (docs/contract.md, 换域名), with the key of the sample unless told otherwise.
export function signed(list: object, master = vector.master) {
  const { d, point } = pair(master)
  const part = (from: number, to: number) => point.subarray(from, to).toString('base64url')
  const key = createPrivateKey({ format: 'jwk', key: { kty: 'EC', crv: 'P-256', d: d.toString('base64url'), x: part(1, 33), y: part(33, 65) } })
  const raw = Buffer.from(JSON.stringify(list))
  return `${raw.toString('base64url')}.${sign('sha256', raw, { key, dsaEncoding: 'ieee-p1363' }).toString('base64url')}`
}
