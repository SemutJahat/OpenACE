import React from 'react';
import {AbsoluteFill, Img, staticFile, useVideoConfig} from 'remotion';
import type {SlideProps} from './types';

export const Slide: React.FC<SlideProps> = ({carousel, index}) => {
  const {height} = useVideoConfig();
  const slide = carousel.slides[index] ?? carousel.slides[0];
  const compact = height < 1200;
  if (!slide) return <AbsoluteFill style={{backgroundColor: carousel.background}} />;

  return (
    <AbsoluteFill
      style={{
        backgroundColor: carousel.background,
        color: carousel.foreground,
        fontFamily: carousel.font,
        padding: 80,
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
      <div style={{fontSize: compact ? 72 : 84, fontWeight: 800, lineHeight: 1.1, color: carousel.accent}}>
        {slide.title}
      </div>
      <div style={{fontSize: compact ? 40 : 46, lineHeight: 1.35}}>{slide.body}</div>
    </AbsoluteFill>
  );
};
