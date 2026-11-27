import type React from 'react';
import type {MotionData, SceneProps} from './types';

export type SceneRegistry = Record<string, React.FC<SceneProps>>;

export const validateMotion = (d: MotionData, registry: SceneRegistry): void => {
  if (!Number.isInteger(d.fps) || d.fps < 24 || d.fps > 60) {
    throw new Error('fps must be an integer from 24 to 60');
  }
  if (d.scenes.length === 0) throw new Error('no scenes');
  let prevEnd = 0;
  for (const s of d.scenes) {
    if (s.end <= s.start || Math.abs(s.start - prevEnd) > 0.001) {
      throw new Error(`scenes must follow one another with no gaps: ${s.id}`);
    }
    prevEnd = s.end;
  }
  for (const s of d.scenes) {
    if (!Object.prototype.hasOwnProperty.call(registry, s.id)) throw new Error(`scene component not found: ${s.id}`);
  }
  if (d.sources.length > 5) throw new Error('at most 5 sources');
  if (d.sourcesTitle !== undefined && typeof d.sourcesTitle !== 'string') {
    throw new Error('sourcesTitle must be a string');
  }
};

export type MotionTimeline = {
  scenes: {from: number; duration: number}[];
  total: number;
};

export const motionTimeline = (d: MotionData): MotionTimeline => {
  const scenes = d.scenes.map((s) => {
    const from = Math.round(s.start * d.fps);
    return {from, duration: Math.round(s.end * d.fps) - from};
  });
  const last = d.scenes[d.scenes.length - 1];
  const sceneEnd = last ? Math.round(last.end * d.fps) : 0;
  const card = d.sources.length > 0 ? Math.round(d.endCardSeconds * d.fps) : 0;
  return {scenes, total: sceneEnd + card};
};
