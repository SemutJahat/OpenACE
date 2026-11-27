import type { PersonaIdentity } from "./api"

/** Accepts RRGGBB or #RRGGBB (any letter case); returns uppercase #RRGGBB, or null. */
export function normalizeHex(s: string): string | null {
  const m = /^#?([0-9a-fA-F]{6})$/.exec(s.trim())
  return m ? `#${m[1].toUpperCase()}` : null
}

type FieldKey = keyof PersonaIdentity | "name" | "description"

export interface PersonaField {
  key: FieldKey
  label: string
  hint: string
  example: string
  multiline: boolean
}

export interface PersonaSection {
  id: string
  title: string
  fields: PersonaField[]
}

const f = (key: FieldKey, label: string, hint: string, example: string, multiline = true): PersonaField => ({
  key, label, hint, example, multiline,
})

export const PERSONA_SECTIONS: PersonaSection[] = [
  {
    id: "dasar",
    title: "Basics",
    fields: [
      f("name", "Brand or channel name", "The name used in all content. Required.", "Sunrise Science", false),
      f("slogan", "Slogan", "One short, memorable sentence.", "Easy science before your coffee gets cold", false),
      f("description", "Short description", "One or two sentences about this brand.", "A short-form science channel for your morning coffee break."),
    ],
  },
  {
    id: "cerita",
    title: "Story and direction",
    fields: [
      f("story", "Brand story", "How this brand began and why it exists.", "Started by two friends in a coffee shop who were tired of stiff, textbook science explanations."),
      f("vision", "Vision", "The long-term state you want to reach.", "Science becomes everyday conversation for everyone."),
      f("mission", "Mission", "What you do every day to reach the vision.", "Explain one science fact in 60 seconds, with no complicated terms."),
      f("culture", "Values and culture", "The values you hold and how the team works.", "Curious, honest about what we don't know, warm and never preachy."),
    ],
  },
  {
    id: "audiens",
    title: "Audience and offerings",
    fields: [
      f("audience", "Target audience", "Who they are, what they need, and what bothers them.", "Curious but busy workers aged 20–35"),
      f("offerings", "Products and services", "What this brand offers.", "A 60-second science video every morning, a weekly newsletter, and a monthly online class."),
    ],
  },
  {
    id: "kepribadian",
    title: "Personality and communication",
    fields: [
      f("personality", "Personality", "A few traits that describe the brand.", "Curious, warm, playful, humble."),
      f("tone", "Tone of voice", "How the brand sounds when it speaks.", "Casual like a chat with a friend, still accurate, with the occasional light joke."),
      f("language", "Language", "The language, level of formality, and words to use and avoid.", "Casual English. Say \"you\" and \"we\". Avoid jargon and the repeated word \"actually\"."),
      f("communication", "Communication style", "How and where the brand speaks, and the formats it prefers.", "60-second vertical videos on TikTok and Reels, a question as the opener, and a closing that invites comments."),
      f("behavior", "Behavior", "How the brand acts and responds. What is and is not allowed.", "Reply to comments within a day. Admit mistakes in a follow-up video. Never attack other creators."),
    ],
  },
  {
    id: "desain",
    title: "Design and senses",
    fields: [
      f("colors", "Colors", "Name, hex code, and role of each color, for example primary, accent, background.", "Espresso Brown #4B2E1E (primary), Steam Orange #F38020 (accent), Milk Cream #FFF4E0 (background)", false),
      f("fonts", "Fonts", "The font for headings and the font for body text.", "Heading: Poppins Bold. Body: Inter Regular.", false),
      f("sensory", "Sensory elements", "Sound, music, jingle, texture, and signature visual touches.", "A short jingle of a spoon clinking in a cup, acoustic lo-fi music, coffee steam in every opener."),
      f("designNotes", "Other design notes", "Other design rules to keep.", "Rounded corners, lots of white space, thin line icons, no more than two lines of text."),
    ],
  },
]

export const emptyIdentity = (): PersonaIdentity => ({
  slogan: "", story: "", vision: "", mission: "", culture: "", audience: "", offerings: "",
  personality: "", tone: "", language: "", communication: "", behavior: "",
  colors: [], fonts: { heading: "", body: "" }, sensory: "", designNotes: "", voice: "",
})

export const PERSONA_EXAMPLE: { name: string; description: string; identity: PersonaIdentity } = {
  name: "Sunrise Science",
  description: "A short-form science channel for your morning coffee break.",
  identity: {
    slogan: "Easy science before your coffee gets cold",
    story: "Started by two friends in a coffee shop who were tired of stiff, textbook science explanations.",
    vision: "Science becomes everyday conversation for everyone.",
    mission: "Explain one science fact in 60 seconds, with no complicated terms.",
    culture: "Curious, honest about what we don't know, warm and never preachy.",
    audience: "Curious but busy workers aged 20–35",
    offerings: "A 60-second science video every morning, a weekly newsletter, and a monthly online class.",
    personality: "Curious, warm, playful, humble.",
    tone: "Casual like a chat with a friend, still accurate, with the occasional light joke.",
    language: "Casual English. Say \"you\" and \"we\". Avoid jargon and the repeated word \"actually\".",
    communication: "60-second vertical videos on TikTok and Reels, a question as the opener, and a closing that invites comments.",
    behavior: "Reply to comments within a day. Admit mistakes in a follow-up video. Never attack other creators.",
    colors: [
      { name: "Espresso Brown", hex: "#4B2E1E", role: "primary" },
      { name: "Steam Orange", hex: "#F38020", role: "accent" },
      { name: "Milk Cream", hex: "#FFF4E0", role: "background" },
    ],
    fonts: { heading: "Poppins Bold", body: "Inter Regular" },
    sensory: "A short jingle of a spoon clinking in a cup, acoustic lo-fi music, coffee steam in every opener.",
    designNotes: "Rounded corners, lots of white space, thin line icons, no more than two lines of text.",
    voice: "",
  },
}

export interface PersonaBasics {
  name: string
  description: string
  identity: PersonaIdentity
}

/** Fills only the empty fields of one section with the example, including the name and description in the Basics section. */
export function applySectionExample(p: PersonaBasics, sectionId: string): PersonaBasics {
  const sec = PERSONA_SECTIONS.find((s) => s.id === sectionId)
  if (!sec) return p
  const out: PersonaIdentity = { ...p.identity, fonts: { ...p.identity.fonts }, colors: [...p.identity.colors] }
  let { name, description } = p
  const ex = PERSONA_EXAMPLE.identity
  for (const { key } of sec.fields) {
    if (key === "name") {
      if (!name.trim()) name = PERSONA_EXAMPLE.name
    } else if (key === "description") {
      if (!description.trim()) description = PERSONA_EXAMPLE.description
    } else if (key === "colors") {
      if (out.colors.length === 0) out.colors = ex.colors.map((c) => ({ ...c }))
    } else if (key === "fonts") {
      if (!out.fonts.heading.trim()) out.fonts.heading = ex.fonts.heading
      if (!out.fonts.body.trim()) out.fonts.body = ex.fonts.body
    } else if (!out[key].trim()) {
      out[key] = ex[key]
    }
  }
  return { name, description, identity: out }
}

export function validatePersona(p: { name: string; identity: PersonaIdentity }): Record<string, string> {
  const errs: Record<string, string> = {}
  if (!p.name.trim()) errs.name = "Name is required"
  p.identity.colors.forEach((c, i) => {
    if (normalizeHex(c.hex) === null) errs[`colors.${i}`] = "Hex must be #RRGGBB"
  })
  return errs
}

export function filledCount(p: { name: string; description: string; identity: PersonaIdentity }): {
  filled: number
  total: number
} {
  let filled = 0
  for (const sec of PERSONA_SECTIONS) {
    for (const { key } of sec.fields) {
      if (key === "name") filled += p.name.trim() ? 1 : 0
      else if (key === "description") filled += p.description.trim() ? 1 : 0
      else if (key === "colors") filled += p.identity.colors.length > 0 ? 1 : 0
      else if (key === "fonts") filled += p.identity.fonts.heading.trim() || p.identity.fonts.body.trim() ? 1 : 0
      else filled += p.identity[key].trim() ? 1 : 0
    }
  }
  return { filled, total: PERSONA_SECTIONS.reduce((n, s) => n + s.fields.length, 0) }
}

/** The server may send an identity with `colors: null` or missing keys; give it the same shape as emptyIdentity(). */
export function normalizeIdentity(raw: Partial<PersonaIdentity> | null | undefined): PersonaIdentity {
  const base = emptyIdentity()
  const r = (raw ?? {}) as Record<string, unknown>
  const out = { ...base } as unknown as Record<string, unknown>
  for (const k of Object.keys(base)) {
    if (k === "colors" || k === "fonts") continue
    if (typeof r[k] === "string") out[k] = r[k]
  }
  const colors = Array.isArray(r.colors) ? (r.colors as Partial<PersonaIdentity["colors"][number]>[]) : []
  const fonts = (r.fonts ?? {}) as Partial<PersonaIdentity["fonts"]>
  return {
    ...(out as unknown as PersonaIdentity),
    colors: colors.map((c) => ({ name: c?.name ?? "", hex: c?.hex ?? "", role: c?.role ?? "" })),
    fonts: {
      heading: typeof fonts.heading === "string" ? fonts.heading : "",
      body: typeof fonts.body === "string" ? fonts.body : "",
    },
  }
}
