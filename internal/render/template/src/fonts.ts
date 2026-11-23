import {getAvailableFonts} from '@remotion/google-fonts';
import type {Theme} from './types';

const FALLBACK = 'sans-serif';

// Loads one Google font by display name. Unknown names and failed loads give sans-serif.
const loadOne = async (name: string): Promise<string> => {
  const entry = getAvailableFonts().find((f) => f.fontFamily.toLowerCase() === name.trim().toLowerCase());
  if (!entry) return FALLBACK;
  try {
    const font = await entry.load();
    // Weights and subsets differ per font, so the options are cast; a font without these
    // weights throws and gets one more try with its defaults.
    const opts = {weights: ['400', '700', '800'], subsets: ['latin']};
    let loaded;
    try {
      loaded = (font.loadFont as (style?: string, o?: unknown) => ReturnType<typeof font.loadFont>)('normal', opts);
    } catch {
      loaded = font.loadFont();
    }
    await loaded.waitUntilDone();
    return `'${entry.fontFamily}', ${FALLBACK}`;
  } catch {
    return FALLBACK;
  }
};

export const loadThemeFonts = async (theme: Theme): Promise<{heading: string; body: string}> => {
  const [heading, body] = await Promise.all([loadOne(theme.headingFont), loadOne(theme.bodyFont)]);
  return {heading, body};
};
