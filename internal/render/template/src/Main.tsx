import React from 'react';
import {AbsoluteFill, Audio, Sequence, staticFile, useVideoConfig} from 'remotion';
import {Scene} from './components/Scene';
import {Captions} from './components/Captions';
import type {MainProps} from './types';

export const Main: React.FC<MainProps> = ({video, pages}) => {
  const {fps} = useVideoConfig();
  const overlap = Math.round(video.transitionSeconds * fps);
  let start = 0;
  const items = video.scenes.map((scene, i) => {
    const len = Math.round(scene.seconds * fps);
    const from = start;
    start += len;
    const isLast = i === video.scenes.length - 1;
    // Each scene runs into the next one so the next can fade in over it.
    const duration = len + (isLast ? 0 : overlap);
    return (
      <Sequence key={i} from={from} durationInFrames={Math.max(1, duration)}>
        <Scene scene={scene} durationInFrames={duration} fadeInFrames={i === 0 ? 0 : overlap} />
      </Sequence>
    );
  });

  return (
    <AbsoluteFill style={{backgroundColor: 'black'}}>
      {items}
      {video.audio ? <Audio src={staticFile(video.audio)} /> : null}
      {video.captions.enabled ? <Captions pages={pages} /> : null}
    </AbsoluteFill>
  );
};
