import type { Figures } from './figures'

// What a reviewer gives a post that passes, and what follows from it. hours: 推荐 shows the posts by their time plus these.
// where: for the KOL, who reads the grades of his posts. Users see one of them, 顶级, as a label on the 发现 page.
export const grades = [
  { grade: 1, name: '顶级', hours: 12, where: '进推荐，排序再加 12 小时，还有【顶级】标签' },
  { grade: 2, name: '人上人', hours: 0, where: '进推荐' },
  { grade: 3, name: 'NPC', hours: 0, where: '不进推荐，只在【关注】和你的主页里' },
]
export const gradeName = (grade: number) => grades.find(g => g.grade === grade)?.name ?? '不通过'
// Columns for Figures.vue: how many posts got each of them.
export const gradeColumns = grades.map((g, i) => ({ name: g.name, of: (f: Figures) => f.grades![i] }))
