import React from 'react';
import {CalculateMetadataFunction, Composition, staticFile} from 'remotion';
import {createTikTokStyleCaptions, type Caption} from '@remotion/captions';
import {Main} from './Main';
import {Slide} from './Slide';
import videoJson from './data/video.json';
import carouselJson from './data/carousel.json';
import type {Alignment, CarouselData, MainProps, SlideProps, VideoData} from './types';

const FPS = 30;
const video = videoJson as VideoData;
const carousel = carouselJson as CarouselData;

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
  const seconds = v.scenes.reduce((sum, s) => sum + s.seconds, 0);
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
    durationInFrames: Math.max(FPS, Math.round(seconds * FPS)),
    props: {...props, pages},
  };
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
      id="Slide"
      component={Slide}
      width={1080}
      height={1350}
      fps={FPS}
      durationInFrames={1}
      defaultProps={{carousel, index: 0} satisfies SlideProps}
    />
    <Composition
      id="SlideSquare"
      component={Slide}
      width={1080}
      height={1080}
      fps={FPS}
      durationInFrames={1}
      defaultProps={{carousel, index: 0} satisfies SlideProps}
    />
  </>
);
