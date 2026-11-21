const IMG = /\.(png|jpe?g|webp|gif)$/i
const AUD = /\.(mp3|wav|m4a|ogg|aac|flac)$/i

export const isImageFile = (n: string) => IMG.test(n)
export const isAudioFile = (n: string) => AUD.test(n)
