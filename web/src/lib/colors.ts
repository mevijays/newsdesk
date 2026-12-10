// White text on every colour meets WCAG AA.
export const PROFILE_COLORS = [
  { name: 'Harbour', value: '#1f5f8b' },
  { name: 'Brick', value: '#a23b2a' },
  { name: 'Pine', value: '#2f6b3a' },
  { name: 'Plum', value: '#7a3b74' },
  { name: 'Ochre', value: '#805300' },
  { name: 'Indigo', value: '#4c4a9e' },
  { name: 'Rose', value: '#a8325a' },
  { name: 'Slate', value: '#4a5a68' },
] as const

const fallback = PROFILE_COLORS[0].value

export const safeColor = (color: string) => (/^#[0-9a-f]{6}$/i.test(color) ? color : fallback)

/** The first colour no other profile uses, so sites are easy to tell apart. */
export function nextColor(used: string[]): string {
  const taken = new Set(used.map((c) => c.toLowerCase()))
  return PROFILE_COLORS.find((c) => !taken.has(c.value))?.value ?? PROFILE_COLORS[used.length % PROFILE_COLORS.length]!.value
}
