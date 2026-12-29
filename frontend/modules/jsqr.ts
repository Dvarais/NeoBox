import jsQR from 'jsqr';

export function decodeQR(
  data: Uint8ClampedArray,
  width: number,
  height: number,
): string | null {
  const result = jsQR(data, width, height);
  return result?.data ?? null;
}
