// How many follow a KOL: 9999, 1.2万, 23万: cut, never rounded up.
export function count(n: number): string {
  if (n < 10000) return String(n)
  const w = Math.floor(n / 1000) / 10
  return `${w < 10 ? w : Math.floor(w)}万`
}
