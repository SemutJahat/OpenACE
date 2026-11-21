import React from 'react';
import {AbsoluteFill, Img, interpolate, staticFile, useCurrentFrame} from 'remotion';
import {SAFE, type SceneData} from '../types';

type Props = {
  scene: SceneData;
  durationInFrames: number; // visible length including the overlap
  fadeInFrames: number;
};

export const Scene: React.FC<Props> = ({scene, durationInFrames, fadeInFrames}) => {
  const frame = useCurrentFrame();
  const t = Math.min(1, frame / Math.max(1, durationInFrames));
  let scale = 1;
  let shiftX = 0;
  switch (scene.motion) {
    case 'zoom-in':
      scale = interpolate(t, [0, 1], [1, 1.12]);
      break;
    case 'zoom-out':
      scale = interpolate(t, [0, 1], [1.12, 1]);
      break;
    case 'pan-left':
      scale = 1.14;
      shiftX = interpolate(t, [0, 1], [6, -6]);
      break;
    case 'pan-right':
      scale = 1.14;
      shiftX = interpolate(t, [0, 1], [-6, 6]);
      break;
  }
  const opacity = fadeInFrames > 0 ? interpolate(frame, [0, fadeInFrames], [0, 1], {extrapolateRight: 'clamp'}) : 1;

  return (
    <AbsoluteFill style={{opacity, backgroundColor: 'black'}}>
      <Img
        src={staticFile(scene.image)}
        style={{
          width: '100%',
          height: '100%',
          objectFit: 'cover',
          transform: `translateX(${shiftX}%) scale(${scale})`,
        }}
      />
      {scene.text ? (
        <div
          style={{
            position: 'absolute',
            top: SAFE.top,
            left: SAFE.side,
            right: SAFE.side,
            maxHeight: 700,
            overflow: 'hidden',
            textAlign: 'center',
            color: 'white',
            fontFamily: 'sans-serif',
            fontWeight: 800,
            fontSize: 72,
            lineHeight: 1.15,
            textShadow: '0 4px 24px rgba(0,0,0,0.8)',
          }}
        >
          {scene.text}
        </div>
      ) : null}
    </AbsoluteFill>
  );
};
