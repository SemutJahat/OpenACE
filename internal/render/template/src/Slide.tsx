import React from 'react';
import {AbsoluteFill, Img, staticFile, useVideoConfig} from 'remotion';
import type {SlideProps} from './types';

// Margin on every side (px), as the carousel-design skill asks.
const MARGIN = 80;

export const Slide: React.FC<SlideProps> = ({carousel, index}) => {
  const {height} = useVideoConfig();
  const slide = carousel.slides[index];
  const compact = height < 1200;
  if (!slide) return <AbsoluteFill style={{backgroundColor: carousel.background}} />;

  const title = (
    <div style={{fontSize: compact ? 72 : 84, fontWeight: 800, lineHeight: 1.1, color: carousel.accent}}>
      {slide.title}
    </div>
  );
  const body = <div style={{fontSize: compact ? 40 : 46, lineHeight: 1.35}}>{slide.body}</div>;
  const layout = slide.layout ?? 'background';

  // Full-bleed image (the Designer leaves empty space at the top for text),
  // text on top inside the margin, over a fade of the background color
  // that keeps it readable.
  if (slide.image && layout === 'background') {
    const bg = carousel.background;
    return (
      <AbsoluteFill style={{backgroundColor: bg, color: carousel.foreground, fontFamily: carousel.font}}>
        <Img src={staticFile(slide.image)} style={{width: '100%', height: '100%', objectFit: 'cover'}} />
        <AbsoluteFill
          style={{
            background: `linear-gradient(to bottom, color-mix(in srgb, ${bg} 80%, transparent) 0%, color-mix(in srgb, ${bg} 45%, transparent) 35%, transparent 60%)`,
          }}
        />
        <AbsoluteFill style={{padding: MARGIN, justifyContent: 'flex-start', gap: compact ? 20 : 28}}>
          {title}
          {body}
        </AbsoluteFill>
      </AbsoluteFill>
    );
  }

  // Card: the image as a rounded card with the text below, or text alone.
  return (
    <AbsoluteFill
      style={{
        backgroundColor: carousel.background,
        color: carousel.foreground,
        fontFamily: carousel.font,
        padding: MARGIN,
        justifyContent: 'center',
        gap: compact ? 24 : 40,
      }}
    >
      {slide.image ? (
        <Img
          src={staticFile(slide.image)}
          style={{
            width: '100%',
            height: compact ? 420 : 620,
            objectFit: 'cover',
            borderRadius: 32,
            flexShrink: 0,
          }}
        />
      ) : null}
      {title}
      {body}
    </AbsoluteFill>
  );
};
