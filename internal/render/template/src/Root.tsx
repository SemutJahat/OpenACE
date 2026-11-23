import React from 'react';
import {CalculateMetadataFunction, Composition, staticFile} from 'remotion';
import {createTikTokStyleCaptions, type Caption} from '@remotion/captions';
import {FPS, timeline} from './timing';
import {Main} from './Main';
import {Slide} from './Slide';
import {Motion} from './Motion';
import {motionTimeline, validateMotion} from './motionData';
import {scenes} from './scenes';
import motionJson from './data/motion.json';
import videoJson from './data/video.json';
import carouselJson from './data/carousel.json';
import type {Alignment, CarouselData, MainProps, MotionData, MotionProps, SlideProps, VideoData} from './types';

const video = videoJson as VideoData;
const carousel = carouselJson as CarouselData;
const motion = motionJson as MotionData;
// Remotion checks a composition's fps when it is registered, before
// calculateMetadata runs. A bad motion.json fps is registered as FPS here so
// calculateMotion's validateMotion reports it in Indonesian instead.
const motionFps = Number.isInteger(motion.fps) && motion.fps >= 24 && motion.fps <= 60 ? motion.fps : FPS;

export const toCaptions = (alignment: Alignment): Caption[] =>
  alignment.words.map((w) => ({
    // Leading space so tokens of one page join into readable text.
    text: ' ' + w.text,
    startMs: Math.round(w.start * 1000),
    endMs: Math.round(w.end * 1000),
    timestampMs: null,
    confidence: null,
  }));

const calculateMain: CalculateMetadataFunction<MainProps> = async ({props}) => {
  const v = props.video;
  let pages: MainProps['pages'] = [];
  if (v.captions.enabled && v.alignment) {
    const res = await fetch(staticFile(v.alignment));
    if (!res.ok) throw new Error(`alignment tidak bisa dibaca: ${v.alignment} (${res.status})`);
    const alignment = (await res.json()) as Alignment;
    pages = createTikTokStyleCaptions({
      captions: toCaptions(alignment),
      combineTokensWithinMilliseconds: v.captions.combineMs,
    }).pages;
  }
  return {
    durationInFrames: timeline(v, FPS).total,
    props: {...props, pages},
  };
};

const calculateMotion: CalculateMetadataFunction<MotionProps> = async ({props}) => {
  const m = props.motion;
  validateMotion(m, scenes);
  let pages: MotionProps['pages'] = [];
  if (m.captions.enabled && m.alignment) {
    const res = await fetch(staticFile(m.alignment));
    if (!res.ok) throw new Error(`alignment tidak bisa dibaca: ${m.alignment} (${res.status})`);
    const alignment = (await res.json()) as Alignment;
    pages = createTikTokStyleCaptions({
      captions: toCaptions(alignment),
      combineTokensWithinMilliseconds: m.captions.combineMs,
    }).pages;
  }
  return {
    durationInFrames: motionTimeline(m).total,
    fps: m.fps,
    props: {...props, pages},
  };
};

const calculateSlide: CalculateMetadataFunction<SlideProps> = ({props}) => {
  const n = props.carousel.slides.length;
  const i = props.index;
  if (!Number.isInteger(i) || i < 0 || i >= n) {
    throw new Error(`slide ke-${i} tidak ada; jumlah slide ${n}`);
  }
  return {};
};

export const RemotionRoot: React.FC = () => (
  <>
    <Composition
      id="Main"
      component={Main}
      width={1080}
      height={1920}
      fps={FPS}
      durationInFrames={FPS}
      defaultProps={{video, pages: []} satisfies MainProps}
      calculateMetadata={calculateMain}
    />
    <Composition
      id="Motion"
      component={Motion}
      width={1080}
      height={1920}
      fps={motionFps}
      durationInFrames={motionFps}
      defaultProps={{motion, pages: []} satisfies MotionProps}
      calculateMetadata={calculateMotion}
    />
    <Composition
      id="Slide"
      component={Slide}
      width={1080}
      height={1350}
      fps={FPS}
      durationInFrames={1}
      defaultProps={{carousel, index: 0} satisfies SlideProps}
      calculateMetadata={calculateSlide}
    />
    <Composition
      id="SlideSquare"
      component={Slide}
      width={1080}
      height={1080}
      fps={FPS}
      durationInFrames={1}
      defaultProps={{carousel, index: 0} satisfies SlideProps}
      calculateMetadata={calculateSlide}
    />
  </>
);
