import React from 'react';
import {AbsoluteFill, Audio, Sequence, staticFile, useVideoConfig} from 'remotion';
import {Scene} from './components/Scene';
import {Captions} from './components/Captions';
import {timeline} from './timing';
import type {MainProps} from './types';

export const Main: React.FC<MainProps> = ({video, pages}) => {
  const {fps} = useVideoConfig();
  const tl = timeline(video, fps);
  const items = video.scenes.map((scene, i) => {
    const isLast = i === video.scenes.length - 1;
    // Each scene runs into the next one so the next can fade in over it.
    const duration = tl.lengths[i] + (isLast ? 0 : tl.overlap);
    return (
      <Sequence key={i} from={tl.froms[i]} durationInFrames={Math.max(1, duration)}>
        <Scene scene={scene} durationInFrames={duration} fadeInFrames={i === 0 ? 0 : tl.overlap} />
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
