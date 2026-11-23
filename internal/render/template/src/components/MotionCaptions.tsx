import React from 'react';
import {useCurrentFrame, useVideoConfig} from 'remotion';
import {SAFE, type CaptionPage} from '../types';

export const MotionCaptions: React.FC<{pages: CaptionPage[]; font: string; accent?: string}> = ({
  pages,
  font,
  accent,
}) => {
  const frame = useCurrentFrame();
  const {fps} = useVideoConfig();
  const ms = (frame / fps) * 1000;
  // The page stays up until the next page starts, so captions do not flicker in gaps.
  const idx = pages.findIndex((p, i) => ms >= p.startMs && ms < (pages[i + 1]?.startMs ?? p.startMs + p.durationMs));
  const page = idx >= 0 ? pages[idx] : undefined;
  if (!page) return null;

  return (
    <div
      style={{
        position: 'absolute',
        left: SAFE.side,
        right: SAFE.side,
        bottom: SAFE.bottom,
        textAlign: 'center',
        fontFamily: font,
        fontWeight: 800,
        fontSize: 64,
        lineHeight: 1.2,
        color: 'white',
        textShadow: '0 4px 20px rgba(0,0,0,0.9)',
        whiteSpace: 'pre-wrap',
      }}
    >
      {page.tokens.map((tok, i) => {
        const active = ms >= tok.fromMs && ms < tok.toMs;
        return (
          <span key={i} style={{color: active ? (accent ?? 'white') : 'white'}}>
            {tok.text}
          </span>
        );
      })}
    </div>
  );
};
