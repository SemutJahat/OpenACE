/** "1 task", "3 tasks": a count with its noun in English. `other` defaults to `one` + "s". */
export function plural(n: number, one: string, other: string = one + "s"): string {
  return `${n} ${n === 1 ? one : other}`
}
