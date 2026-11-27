import React, {useEffect, useState} from 'react';
import {AbsoluteFill, Audio, Sequence, continueRender, delayRender, staticFile} from 'remotion';
import {MotionCaptions} from './components/MotionCaptions';
import {SourcesCard} from './components/SourcesCard';
import {loadThemeFonts} from './fonts';
import {motionTimeline} from './motionData';
import {scenes} from './scenes';
import type {MotionProps, Theme} from './types';

export const Motion: React.FC<MotionProps> = ({motion, pages}) => {
  const [fonts, setFonts] = useState<{heading: string; body: string} | null>(null);
  useEffect(() => {
    const handle = delayRender('fonts');
    // loadThemeFonts never throws; every failure is already sans-serif.
    loadThemeFonts(motion.theme).then((f) => {
      setFonts(f);
      continueRender(handle);
    });
  }, [motion.theme]);
  if (!fonts) return null;

  // Scenes and cards get the resolved CSS font stacks, never the raw names.
  const theme: Theme = {...motion.theme, headingFont: fonts.heading, bodyFont: fonts.body};
  const tl = motionTimeline(motion);
  const sceneEnd = tl.scenes.length ? tl.scenes[tl.scenes.length - 1].from + tl.scenes[tl.scenes.length - 1].duration : 0;

  return (
    <AbsoluteFill style={{backgroundColor: 'black'}}>
      {motion.scenes.map((s, i) => {
        const Comp = scenes[s.id];
        const {from, duration} = tl.scenes[i];
        return (
          <Sequence key={s.id} from={from} durationInFrames={Math.max(1, duration)}>
            <Comp durationInFrames={duration} theme={theme} />
          </Sequence>
        );
      })}
      {motion.sources.length > 0 ? (
        <Sequence from={sceneEnd} durationInFrames={Math.max(1, tl.total - sceneEnd)}>
          <SourcesCard sources={motion.sources} title={motion.sourcesTitle} logo={motion.logo} theme={theme} />
        </Sequence>
      ) : null}
      {motion.audio ? <Audio src={staticFile(motion.audio)} /> : null}
      {motion.captions.enabled ? <MotionCaptions pages={pages} font={fonts.body} accent={motion.theme.colors[0]} /> : null}
    </AbsoluteFill>
  );
};
