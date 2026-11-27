import React, {useState} from 'react';
import {AbsoluteFill, Img, staticFile} from 'remotion';
import {SAFE, type MotionSource, type Theme} from '../types';

type Props = {
  sources: MotionSource[];
  title?: string;
  logo: string;
  theme: Theme; // fonts already resolved
};

export const SourcesCard: React.FC<Props> = ({sources, title, logo, theme}) => {
  // A logo that fails to load is hidden instead of cancelling the render:
  // with onError, Remotion calls it after the retries, and unmounting the
  // <Img> releases its delayRender handle.
  const [logoFailed, setLogoFailed] = useState(false);
  return (
    <AbsoluteFill
      style={{
        backgroundColor: theme.colors[1] ?? '#101820',
        paddingTop: SAFE.top,
        paddingBottom: SAFE.bottom,
        paddingLeft: SAFE.side,
        paddingRight: SAFE.side,
        justifyContent: 'center',
        color: 'white',
      }}
    >
      <div
        style={{
          fontFamily: theme.headingFont,
          fontWeight: 800,
          fontSize: 84,
          color: theme.colors[0] ?? 'white',
          marginBottom: 48,
        }}
      >
        {title && title.trim() !== '' ? title : 'Sources'}
      </div>
      {sources.map((s, i) => (
        <div
          key={i}
          style={{fontFamily: theme.bodyFont, fontWeight: 400, fontSize: 44, lineHeight: 1.3, marginBottom: 28}}
        >
          {s.title} — {s.site}
        </div>
      ))}
      {logo && !logoFailed ? (
        <Img
          src={staticFile(logo)}
          maxRetries={1}
          onError={() => {
            console.warn(`cannot load the logo, Sources card without logo: ${logo}`);
            setLogoFailed(true);
          }}
          style={{marginTop: 48, maxWidth: 360, maxHeight: 160, objectFit: 'contain', alignSelf: 'flex-start'}}
        />
      ) : null}
    </AbsoluteFill>
  );
};
