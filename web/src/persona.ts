import type { PersonaIdentity } from "./api"

/** Terima RRGGBB atau #RRGGBB (huruf apa pun); kembalikan #RRGGBB huruf besar, atau null. */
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
    title: "Dasar",
    fields: [
      f("name", "Nama brand/channel", "Nama yang dipakai di semua konten. Wajib diisi.", "Kopi Pagi Sains", false),
      f("slogan", "Slogan", "Satu kalimat pendek yang mudah diingat.", "Sains ringan sebelum kopimu dingin", false),
      f("description", "Deskripsi singkat", "Satu atau dua kalimat tentang brand ini.", "Channel sains populer berdurasi pendek untuk teman ngopi pagi."),
    ],
  },
  {
    id: "cerita",
    title: "Cerita dan arah",
    fields: [
      f("story", "Cerita brand", "Bagaimana brand ini berawal dan kenapa ada.", "Berawal dari obrolan dua sahabat di warung kopi yang bosan dengan penjelasan sains yang kaku."),
      f("vision", "Visi", "Keadaan yang ingin dicapai dalam jangka panjang.", "Sains jadi bahan obrolan sehari-hari semua orang."),
      f("mission", "Misi", "Apa yang dikerjakan tiap hari untuk mencapai visi.", "Menjelaskan satu fakta sains dalam 60 detik, tanpa istilah rumit."),
      f("culture", "Nilai dan budaya", "Nilai yang dipegang dan cara tim bekerja.", "Rasa ingin tahu, jujur soal batas pengetahuan, hangat dan tidak menggurui."),
    ],
  },
  {
    id: "audiens",
    title: "Audiens dan penawaran",
    fields: [
      f("audience", "Target audiens", "Siapa mereka, apa yang dibutuhkan, dan apa yang mengganggu mereka.", "Pekerja 20–35 tahun yang penasaran tapi sibuk"),
      f("offerings", "Produk dan layanan", "Apa yang ditawarkan brand ini.", "Video sains 60 detik tiap pagi, buletin mingguan, dan kelas daring bulanan."),
    ],
  },
  {
    id: "kepribadian",
    title: "Kepribadian dan komunikasi",
    fields: [
      f("personality", "Kepribadian", "Beberapa sifat yang menggambarkan brand.", "Penasaran, hangat, jenaka, rendah hati."),
      f("tone", "Nada bicara", "Cara brand terdengar saat berbicara.", "Santai seperti teman ngobrol, tetap akurat, sesekali bercanda ringan."),
      f("language", "Bahasa", "Bahasa, tingkat keformalan, kata yang dipakai dan dihindari.", "Bahasa Indonesia santai. Pakai \"kamu\" dan \"kita\". Hindari jargon dan kata \"sebenarnya\" berulang."),
      f("communication", "Gaya komunikasi", "Bagaimana dan di mana brand berbicara, format yang disukai.", "Video vertikal 60 detik di TikTok dan Reels, pembuka berupa pertanyaan, penutup mengajak komentar."),
      f("behavior", "Perilaku", "Cara brand bertindak dan menanggapi. Apa yang boleh dan tidak.", "Membalas komentar dalam sehari. Mengakui kesalahan di video lanjutan. Tidak menyerang kreator lain."),
    ],
  },
  {
    id: "desain",
    title: "Desain dan indra",
    fields: [
      f("colors", "Warna", "Nama, kode hex, dan peran tiap warna, misalnya utama, aksen, latar.", "Cokelat Espresso #4B2E1E (utama), Oranye Uap #F38020 (aksen), Krem Susu #FFF4E0 (latar)", false),
      f("fonts", "Font", "Font untuk judul dan font untuk isi.", "Judul: Poppins Bold. Isi: Inter Regular.", false),
      f("sensory", "Elemen indra", "Suara, musik, jingle, tekstur, dan unsur visual khas.", "Jingle pendek bunyi sendok di cangkir, musik lo-fi akustik, uap kopi di tiap pembuka."),
      f("designNotes", "Catatan desain lain", "Aturan desain lain yang perlu dijaga.", "Sudut membulat, banyak ruang kosong, ikon garis tipis, teks tidak lebih dari dua baris."),
    ],
  },
]

export const emptyIdentity = (): PersonaIdentity => ({
  slogan: "", story: "", vision: "", mission: "", culture: "", audience: "", offerings: "",
  personality: "", tone: "", language: "", communication: "", behavior: "",
  colors: [], fonts: { heading: "", body: "" }, sensory: "", designNotes: "", voice: "",
})

export const PERSONA_EXAMPLE: { name: string; description: string; identity: PersonaIdentity } = {
  name: "Kopi Pagi Sains",
  description: "Channel sains populer berdurasi pendek untuk teman ngopi pagi.",
  identity: {
    slogan: "Sains ringan sebelum kopimu dingin",
    story: "Berawal dari obrolan dua sahabat di warung kopi yang bosan dengan penjelasan sains yang kaku.",
    vision: "Sains jadi bahan obrolan sehari-hari semua orang.",
    mission: "Menjelaskan satu fakta sains dalam 60 detik, tanpa istilah rumit.",
    culture: "Rasa ingin tahu, jujur soal batas pengetahuan, hangat dan tidak menggurui.",
    audience: "Pekerja 20–35 tahun yang penasaran tapi sibuk",
    offerings: "Video sains 60 detik tiap pagi, buletin mingguan, dan kelas daring bulanan.",
    personality: "Penasaran, hangat, jenaka, rendah hati.",
    tone: "Santai seperti teman ngobrol, tetap akurat, sesekali bercanda ringan.",
    language: "Bahasa Indonesia santai. Pakai \"kamu\" dan \"kita\". Hindari jargon dan kata \"sebenarnya\" berulang.",
    communication: "Video vertikal 60 detik di TikTok dan Reels, pembuka berupa pertanyaan, penutup mengajak komentar.",
    behavior: "Membalas komentar dalam sehari. Mengakui kesalahan di video lanjutan. Tidak menyerang kreator lain.",
    colors: [
      { name: "Cokelat Espresso", hex: "#4B2E1E", role: "utama" },
      { name: "Oranye Uap", hex: "#F38020", role: "aksen" },
      { name: "Krem Susu", hex: "#FFF4E0", role: "latar" },
    ],
    fonts: { heading: "Poppins Bold", body: "Inter Regular" },
    sensory: "Jingle pendek bunyi sendok di cangkir, musik lo-fi akustik, uap kopi di tiap pembuka.",
    designNotes: "Sudut membulat, banyak ruang kosong, ikon garis tipis, teks tidak lebih dari dua baris.",
    voice: "",
  },
}

export interface PersonaBasics {
  name: string
  description: string
  identity: PersonaIdentity
}

/** Isi hanya kolom kosong milik satu seksi dengan contoh, termasuk nama dan deskripsi di seksi Dasar. */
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
  if (!p.name.trim()) errs.name = "Nama wajib diisi"
  p.identity.colors.forEach((c, i) => {
    if (normalizeHex(c.hex) === null) errs[`colors.${i}`] = "Hex harus #RRGGBB"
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

/** Server bisa mengirim identitas dengan `colors: null` atau kunci hilang; samakan bentuknya dengan emptyIdentity(). */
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
