export type Motion = 'zoom-in' | 'zoom-out' | 'pan-left' | 'pan-right' | 'none';

export type SceneData = {
  image: string;
  seconds: number;
  motion: Motion;
  text?: string;
};

export type VideoData = {
  audio: string | null;
  alignment: string | null;
  transitionSeconds: number;
  captions: {enabled: boolean; combineMs: number};
  scenes: SceneData[];
};

export type AlignmentWord = {text: string; start: number; end: number};
export type Alignment = {words: AlignmentWord[]};

export type CaptionToken = {text: string; fromMs: number; toMs: number};
export type CaptionPage = {text: string; startMs: number; durationMs: number; tokens: CaptionToken[]};

export type MainProps = {
  video: VideoData;
  pages: CaptionPage[];
};

// background (default): image full-bleed, text on top of it at the top.
// card: image as a rounded card with the text below.
export type SlideLayout = 'background' | 'card';

export type SlideData = {image: string | null; title: string; body: string; layout?: SlideLayout};

export type CarouselData = {
  background: string;
  foreground: string;
  accent: string;
  font: string;
  slides: SlideData[];
};

export type SlideProps = {
  carousel: CarouselData;
  index: number;
};

export type Theme = {colors: string[]; headingFont: string; bodyFont: string};

export type MotionScene = {id: string; start: number; end: number};
export type MotionSource = {title: string; site: string};

export type MotionData = {
  fps: number;
  audio: string; // "" = no audio
  alignment: string; // "" = no captions source
  scenes: MotionScene[];
  captions: {enabled: boolean; combineMs: number};
  theme: Theme;
  logo: string; // "" = no logo
  sources: MotionSource[];
  sourcesTitle?: string; // title of the sources card; blank or absent = "Sources"
  endCardSeconds: number;
};

export type MotionProps = {
  motion: MotionData;
  pages: CaptionPage[];
};

export type SceneProps = {durationInFrames: number; theme: Theme};

// Safe zone for 9:16 (px).
export const SAFE = {top: 250, bottom: 420, side: 80} as const;
