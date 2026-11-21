import React from 'react';
import {
  AbsoluteFill,
  Audio,
  Composition,
  Img,
  interpolate,
  staticFile,
  useCurrentFrame,
  useVideoConfig,
} from 'remotion';
import alignment from '../public/alignment.json';

const Short: React.FC = () => {
  const frame = useCurrentFrame();
  const {fps, durationInFrames} = useVideoConfig();
  const scale = interpolate(frame, [0, durationInFrames], [1, 1.15]);
  const ms = (frame / fps) * 1000;
  const current = alignment.find((w) => ms >= w.startMs && ms < w.endMs);

  return (
    <AbsoluteFill style={{backgroundColor: 'black'}}>
      <Img
        src={staticFile('bg.svg')}
        style={{width: '100%', height: '100%', transform: `scale(${scale})`}}
      />
      <Audio src={staticFile('narration.wav')} />
      <AbsoluteFill style={{justifyContent: 'flex-end', alignItems: 'center', paddingBottom: 300}}>
        {current ? (
          <div style={{color: 'white', fontSize: 120, fontWeight: 800, fontFamily: 'sans-serif'}}>
            {current.word}
          </div>
        ) : null}
      </AbsoluteFill>
    </AbsoluteFill>
  );
};

export const RemotionRoot: React.FC = () => (
  <Composition id="Short" component={Short} width={1080} height={1920} fps={30} durationInFrames={90} />
);
