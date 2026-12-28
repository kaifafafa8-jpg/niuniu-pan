import { writeFileSync } from 'node:fs'
import { publicKey, signed, vector } from '../web/shell/e2e/list.ts'

// The domain lists the trial app gives out, before and after the move of the drive, and the key they are signed with.
const list = (v: number, drive: string) =>
  signed({ v, drive, backups: ['https://localhost:8443/a', 'https://localhost:8443/b'], mail: 'help@example.com' })
const files = { 'list-old': list(1, 'https://localhost:8441'), 'list-new': list(2, 'https://localhost:8442'), key: publicKey(vector.master) }
for (const [name, text] of Object.entries(files)) writeFileSync(`${process.argv[2]}/${name}`, text)
