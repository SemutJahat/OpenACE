import React from 'react';
import {AbsoluteFill, interpolate, useCurrentFrame} from 'remotion';
import type {SceneProps} from '../types';

// Minimal placeholder scene so the template renders out of the box.
export const Contoh: React.FC<SceneProps> = ({durationInFrames, theme}) => {
  const frame = useCurrentFrame();
  const opacity = interpolate(frame, [0, 15], [0, 1], {extrapolateRight: 'clamp'});
  const scale = interpolate(frame, [0, durationInFrames], [0.9, 1]);
  return (
    <AbsoluteFill
      style={{
        backgroundColor: theme.colors[1] ?? '#101820',
        alignItems: 'center',
        justifyContent: 'center',
      }}
    >
      <div
        style={{
          fontFamily: theme.headingFont,
          fontWeight: 800,
          fontSize: 120,
          color: 'white',
          opacity,
          transform: `scale(${scale})`,
        }}
      >
        Example
      </div>
    </AbsoluteFill>
  );
};
