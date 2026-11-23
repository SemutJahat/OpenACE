import type React from 'react';
import type {SceneProps} from '../types';
import {Contoh} from './Contoh';

// The Animator registers one component per scene id here.
export const scenes: Record<string, React.FC<SceneProps>> = {
  contoh: Contoh,
};
