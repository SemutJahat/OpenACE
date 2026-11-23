import type {Theme} from './types';

const FALLBACK = 'sans-serif';
const TIMEOUT_MS = 15000;

type Face = {weight: string; style: string; unicodeRange: string; url: string};
type Parsed = {family: string; faces: Face[]};

// Pulls the @font-face blocks out of a Google Fonts css2 response. Google puts
// a subset comment (/* latin */, /* cyrillic */, …) before each block; only
// the latin faces are kept, or every face when there is no latin block.
const parseFaces = (css: string): Parsed | null => {
  const all: {subset: string; face: Face}[] = [];
  let family = '';
  for (const m of css.matchAll(/(?:\/\*\s*([\w-]+)\s*\*\/\s*)?@font-face\s*{([^}]*)}/g)) {
    const body = m[2];
    const fam = /font-family:\s*['"]?([^;'"]+)['"]?\s*;/.exec(body)?.[1];
    const url = /src:[^;]*url\(['"]?([^)'"]+)['"]?\)/.exec(body)?.[1];
    if (!fam || !url) continue;
    family = fam.trim();
    all.push({
      subset: m[1] ?? '',
      face: {
        weight: /font-weight:\s*([^;]+);/.exec(body)?.[1].trim() ?? '400',
        style: /font-style:\s*([^;]+);/.exec(body)?.[1].trim() ?? 'normal',
        unicodeRange: /unicode-range:\s*([^;]+);/.exec(body)?.[1].trim() ?? 'U+0-10FFFF',
        url,
      },
    });
  }
  if (!all.length) return null;
  const latin = all.filter((f) => f.subset === 'latin');
  return {family, faces: (latin.length ? latin : all).map((f) => f.face)};
};

// The css2 stylesheet for name, or null when Google rejects it. Google's 400
// answer has no CORS header, so in the browser a rejected name is a failed
// fetch, not a 400 response: both count as a rejection.
const fetchCss = async (name: string, withWeights: boolean): Promise<string | null> => {
  const fam = encodeURIComponent(name).replace(/%20/g, '+');
  const weights = withWeights ? ':wght@400;700;800' : '';
  try {
    const res = await fetch(`https://fonts.googleapis.com/css2?family=${fam}${weights}&display=block`);
    return res.ok ? await res.text() : null;
  } catch {
    return null;
  }
};

// The faces Google serves for name, or null when Google rejects the name
// (an error answer, or CSS with no faces).
const fetchFaces = async (name: string): Promise<Parsed | null> => {
  // Without weights when a weight is missing for this font.
  const css = (await fetchCss(name, true)) ?? (await fetchCss(name, false));
  return css === null ? null : parseFaces(css);
};

// Trailing weight and style words, as in "Poppins Bold" or "Inter-SemiBold".
const STYLE_SUFFIX =
  /[\s-]+(?:thin|hairline|extra[\s-]?light|ultra[\s-]?light|light|regular|normal|book|medium|semi[\s-]?bold|demi[\s-]?bold|extra[\s-]?bold|ultra[\s-]?bold|bold|black|heavy|italic|oblique)$/i;

// The family without its trailing weight and style words. A separator is
// required before each word, so the name is never stripped to nothing.
export const bareFamily = (name: string): string => {
  let out = name.trim();
  for (let m = STYLE_SUFFIX.exec(out); m; m = STYLE_SUFFIX.exec(out)) {
    out = out.slice(0, m.index).trim();
  }
  return out || name.trim();
};

const loadFromGoogle = async (name: string): Promise<string> => {
  let parsed = await fetchFaces(name);
  const bare = bareFamily(name);
  // Names like "Poppins Bold" are not Google families: retry once with the
  // family itself (the weights it needs are loaded anyway).
  if (!parsed && bare && bare !== name) parsed = await fetchFaces(bare);
  if (!parsed) return FALLBACK;
  const {family, faces} = parsed;
  await Promise.all(
    faces.map(async (f) => {
      const face = new FontFace(family, `url(${f.url})`, {
        weight: f.weight,
        style: f.style,
        unicodeRange: f.unicodeRange,
      });
      await face.load();
      document.fonts.add(face);
    }),
  );
  return `'${family}', ${FALLBACK}`;
};

// Never throws and never leaves anything pending: every failure is sans-serif.
const loadOne = async (name: string): Promise<string> => {
  const clean = name.trim();
  if (!clean || /['"\;{}]/.test(clean)) return FALLBACK;
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    return await Promise.race([
      loadFromGoogle(clean),
      new Promise<string>((resolve) => {
        timer = setTimeout(() => resolve(FALLBACK), TIMEOUT_MS);
      }),
    ]);
  } catch {
    return FALLBACK;
  } finally {
    clearTimeout(timer);
  }
};

export const loadThemeFonts = async (theme: Theme): Promise<{heading: string; body: string}> => {
  const h = loadOne(theme.headingFont);
  // The same name for heading and body is fetched once.
  const b = theme.bodyFont.trim() === theme.headingFont.trim() ? h : loadOne(theme.bodyFont);
  const [heading, body] = await Promise.all([h, b]);
  return {heading, body};
};
