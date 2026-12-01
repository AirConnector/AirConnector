export function fuzzyScore(query: string, text: string): number {
  const needle = query.trim().toLowerCase()
  if (!needle) return 1
  const haystack = text.toLowerCase()
  if (!haystack) return -1
  const direct = haystack.indexOf(needle)
  if (direct >= 0) return 120 - Math.min(direct, 80)

  let position = 0
  let gaps = 0
  let last = -1
  for (const char of needle) {
    const found = haystack.indexOf(char, position)
    if (found < 0) return -1
    if (last >= 0) gaps += found - last - 1
    last = found
    position = found + 1
  }
  return Math.max(1, 60 - gaps)
}

export function bestFuzzyScore(query: string, fields: string[]): number {
  let best = -1
  for (const field of fields) {
    const score = fuzzyScore(query, field)
    if (score > best) best = score
  }
  return best
}
