// OpenACE render protocol: one JSON argument, one JSON object per stdout line.
// On SIGTERM Remotion closes its browser (Chrome) and the process exits.
import path from 'node:path';

// Only protocol lines may reach stdout; library logging goes to stderr.
console.log = console.error;
console.info = console.error;

import {bundle} from '@remotion/bundler';
import {renderMedia, renderStill, selectComposition} from '@remotion/renderer';

const emit = (obj) => process.stdout.write(JSON.stringify(obj) + '\n');
const logLevel = 'error';

const clamp01 = (x) => Math.max(0, Math.min(1, x));

async function main() {
  const req = JSON.parse(process.argv[2] ?? '');
  const {mode, entry, publicDir, composition = 'Main', inputProps = {}} = req;
  // GPU only when the owner turned it on (req.gpu), and only on macOS.
  // VideoToolbox is on every Mac, and Remotion falls back to libx264 when its
  // ffmpeg lacks h264_videotoolbox. On Linux and Windows Remotion would pick
  // h264_nvenc whenever its ffmpeg build has it, whether or not an NVIDIA GPU
  // exists, so those always keep software encoding and Chrome's own GL choice.
  const gpu = req.gpu === true && process.platform === 'darwin';
  // Hardware encoders get no CRF from Remotion; without a bitrate VideoToolbox
  // falls back to a very low default, so set one fit for 1080x1920 at 30 fps.
  const encodeOptions = gpu ? {hardwareAcceleration: 'if-possible', videoBitrate: '10M'} : {};
  // ANGLE on Metal: Chrome draws frames on the GPU.
  const chromiumOptions = gpu ? {gl: 'angle'} : {};
  if (!['video', 'still', 'stills'].includes(mode)) throw new Error(`mode tidak dikenal: ${mode}`);
  if (!entry || !publicDir) throw new Error('entry dan publicDir wajib diisi');

  emit({type: 'progress', stage: 'bundling', progress: 0});
  // The bundle goes in bundleDir, a folder of this run that OpenACE deletes
  // afterwards (Remotion's default, a temp folder, is never cleaned up).
  // public/ is linked into it instead of copied.
  const serveUrl = await bundle({
    entryPoint: entry,
    publicDir,
    outDir: req.bundleDir || null,
    symlinkPublicDir: true,
    logLevel,
    onProgress: (p) => emit({type: 'progress', stage: 'bundling', progress: clamp01(p / 100)}),
  });
  const comp = await selectComposition({serveUrl, id: composition, inputProps, logLevel, chromiumOptions});
  const info = {
    durationInFrames: comp.durationInFrames,
    fps: comp.fps,
    width: comp.width,
    height: comp.height,
  };
  const files = [];

  if (mode === 'video') {
    if (!req.out) throw new Error('out wajib diisi');
    await renderMedia({
      composition: comp,
      serveUrl,
      codec: 'h264',
      audioCodec: 'aac',
      outputLocation: req.out,
      inputProps,
      logLevel,
      chromiumOptions,
      ...encodeOptions,
      onProgress: (p) => {
        // Frames render first; once all are rendered the rest is encoding/muxing.
        const stage = p.renderedFrames >= comp.durationInFrames ? 'encoding' : 'rendering';
        emit({type: 'progress', stage, progress: clamp01(p.progress)});
      },
    });
    files.push(path.resolve(req.out));
  } else if (mode === 'still') {
    if (!req.out) throw new Error('out wajib diisi');
    emit({type: 'progress', stage: 'rendering', progress: 0});
    await renderStill({
      composition: comp,
      serveUrl,
      output: req.out,
      inputProps,
      logLevel,
      frame: req.frame ?? 0,
      scale: req.scale ?? 1,
      imageFormat: 'png',
      chromiumOptions,
    });
    files.push(path.resolve(req.out));
  } else {
    if (!req.outDir || !Array.isArray(req.frames) || req.frames.length === 0) {
      throw new Error('outDir dan frames wajib diisi');
    }
    for (let i = 0; i < req.frames.length; i++) {
      emit({type: 'progress', stage: 'rendering', progress: i / req.frames.length});
      const out = path.join(req.outDir, `frame-${req.frames[i]}.png`);
      await renderStill({
        composition: comp,
        serveUrl,
        output: out,
        inputProps,
        logLevel,
        frame: req.frames[i],
        scale: req.scale ?? 1,
        imageFormat: 'png',
        chromiumOptions,
      });
      files.push(path.resolve(out));
    }
  }
  emit({type: 'progress', stage: mode === 'video' ? 'encoding' : 'rendering', progress: 1});
  emit({type: 'done', ...info, files});
}

let failed = false;
const fail = (err) => {
  if (failed) return;
  failed = true;
  emit({type: 'error', message: err instanceof Error ? err.message : String(err)});
  process.exitCode = 1;
  // Remotion may leave handles open; exit once stdout has drained.
  process.stdout.write('', () => setTimeout(() => process.exit(1), 50));
};
process.on('unhandledRejection', fail);
process.on('uncaughtException', fail);
main().catch(fail);
