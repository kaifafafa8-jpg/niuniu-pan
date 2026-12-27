export type Part = { text: string; change: 'new' | 'gone' | null }

// diff compares two texts clause by clause (up to a punctuation mark or the end of a line). Letter by letter would be
// exact, but nobody can read the result.
export function diff(before: string, after: string): Part[] {
  const [a, b] = [before, after].map(t => t.match(/[^，。！？；、,.!?;\n]*[，。！？；、,.!?;]+|[^，。！？；、,.!?;\n]+|\n/g) ?? [])
  // same[i][j]: the most clauses that a from i on and b from j on have in common, in order.
  const same = Array.from({ length: a.length + 1 }, () => new Array<number>(b.length + 1).fill(0))
  for (let i = a.length - 1; i >= 0; i--)
    for (let j = b.length - 1; j >= 0; j--) same[i][j] = a[i] === b[j] ? same[i + 1][j + 1] + 1 : Math.max(same[i + 1][j], same[i][j + 1])
  const parts: Part[] = []
  let i = 0, j = 0
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) parts.push({ text: (i++, b[j++]), change: null })
    else if (j === b.length || (i < a.length && same[i + 1][j] >= same[i][j + 1])) parts.push({ text: a[i++], change: 'gone' })
    else parts.push({ text: b[j++], change: 'new' })
  }
  return parts
}
