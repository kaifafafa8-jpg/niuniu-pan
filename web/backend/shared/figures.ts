export type By = 'day' | 'week' | 'month'
export const bys: [By, string][] = [['day', '日'], ['week', '周'], ['month', '月']]

// posts: sent in for the first time in this period (edits and added videos are not posts). passed, rejected and grades
// say what has become of those posts by now, so taking one down later changes the day it was sent.
export type Figures = {
  posts: number; passed: number; rejected: number; fans: number; saves: number
  grades?: number[] // how many got each of the grades, in the order of grades.ts. Not in what a KOL is told.
}

// The name of the period that begins on this day (2026-12-21).
export function periodName(by: By, from: string): string {
  const first = new Date(`${from}T00:00`)
  const day = (d: Date) => `${d.getMonth() + 1}月${d.getDate()}日`
  if (by === 'month') return `${first.getFullYear()}年${first.getMonth() + 1}月`
  if (by === 'day') return `${day(first)} 周${'日一二三四五六'[first.getDay()]}`
  const last = new Date(first)
  last.setDate(last.getDate() + 6)
  return `${day(first)} 至 ${day(last)}`
}
