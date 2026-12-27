import type { Figures } from './figures'

// What a reviewer gives a post that passes. 推荐 shows the posts by their time plus these hours.
// Never for the KOL back office, not even in its script: a KOL is not told that there are grades.
export const grades = [
  { grade: 1, name: '夯', hours: 48 },
  { grade: 2, name: '顶级', hours: 24 },
  { grade: 3, name: '人上人', hours: 12 },
  { grade: 4, name: 'NPC', hours: 0 },
]
export const gradeName = (grade: number) => grades.find(g => g.grade === grade)?.name ?? '不通过'
// Columns for Figures.vue: how many posts got each of them.
export const gradeColumns = grades.map((g, i) => ({ name: g.name, of: (f: Figures) => f.grades![i] }))
