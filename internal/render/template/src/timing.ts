import type {VideoData} from './types';

export const FPS = 30;

export type Timeline = {
  froms: number[];
  lengths: number[]; // frames per scene, without overlap
  overlap: number; // crossfade frames, never longer than the shortest scene
  total: number;
};

// Cumulative rounding so scene boundaries never drift from the total.
export const timeline = (video: Pick<VideoData, 'scenes' | 'transitionSeconds'>, fps = FPS): Timeline => {
  const froms: number[] = [];
  const lengths: number[] = [];
  let cum = 0;
  let prevEnd = 0;
  for (const s of video.scenes) {
    cum += s.seconds;
    const end = Math.round(cum * fps);
    froms.push(prevEnd);
    lengths.push(Math.max(1, end - prevEnd));
    prevEnd = end;
  }
  const shortest = lengths.length ? Math.min(...lengths) : 0;
  const overlap = Math.max(0, Math.min(Math.round(video.transitionSeconds * fps), shortest));
  return {froms, lengths, overlap, total: Math.max(fps, prevEnd)};
};
