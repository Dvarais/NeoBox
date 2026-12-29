// Unified SVG icon registry shared by JSX <Icon /> components and iconSvg() strings.

export type IconShape =
  | readonly ['path', string]
  | readonly ['circle', number, number, number]
  | readonly ['line', number, number, number, number]
  | readonly ['polyline', string]
  | readonly ['polygon', string]
  | readonly ['rect', number, number, number, number, number?, number?];

export const ICON_SHAPES = {
  home: [
    ['path', 'm3 9 9-7 9 7v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z'],
    ['polyline', '9 22 9 12 15 12 15 22'],
  ],
  globe: [
    ['circle', 12, 12, 10],
    ['line', 2, 12, 22, 12],
    ['path', 'M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z'],
  ],
  globeAlt: [
    ['circle', 12, 12, 10],
    ['path', 'M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20'],
    ['path', 'M2 12h20'],
  ],
  clock: [
    ['circle', 12, 12, 10],
    ['polyline', '12 6 12 12 16 14'],
  ],
  gitBranch: [
    ['line', 6, 3, 6, 15],
    ['circle', 18, 6, 3],
    ['circle', 6, 18, 3],
    ['path', 'M18 9a9 9 0 0 1-9 9'],
  ],
  link: [
    ['path', 'M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71'],
    ['path', 'M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71'],
  ],
  settings: [
    [
      'path',
      'M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.1a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z',
    ],
    ['circle', 12, 12, 3],
  ],
  fileText: [
    ['path', 'M13 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9z'],
    ['polyline', '13 2 13 9 20 9'],
    ['line', 9, 13, 15, 13],
    ['line', 9, 17, 15, 17],
    ['line', 9, 9, 10, 9],
  ],
  minimize: [['line', 5, 12, 19, 12]],
  x: [
    ['line', 18, 6, 6, 18],
    ['line', 6, 6, 18, 18],
  ],
  power: [
    ['path', 'M18.36 6.64a9 9 0 1 1-12.73 0'],
    ['line', 12, 2, 12, 12],
  ],
  shield: [['path', 'M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z']],
  shieldAlert: [
    ['path', 'M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z'],
    ['line', 12, 9, 12, 13],
    ['line', 12, 17, 12.01, 17],
  ],
  shieldCheck: [
    ['path', 'M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z'],
    ['path', 'm9 12 2 2 4-4'],
  ],
  chevronRight: [['polyline', '9 18 15 12 9 6']],
  chevronDown: [['polyline', '6 9 12 15 18 9']],
  chevronUp: [['polyline', '18 15 12 9 6 15']],
  trafficFlow: [
    ['path', 'M7 3v18'],
    ['polyline', '3 17 7 21 11 17'],
    ['path', 'M17 21V3'],
    ['polyline', '13 7 17 3 21 7'],
  ],
  arrowDown: [
    ['line', 12, 5, 12, 19],
    ['polyline', '19 12 12 19 5 12'],
  ],
  arrowUp: [
    ['line', 12, 19, 12, 5],
    ['polyline', '5 12 12 5 19 12'],
  ],
  arrowRight: [
    ['line', 5, 12, 19, 12],
    ['polyline', '12 5 19 12 12 19'],
  ],
  refresh: [
    ['path', 'M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8'],
    ['path', 'M21 3v5h-5'],
    ['path', 'M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16'],
    ['path', 'M8 16H3v5'],
  ],
  rotateHalf: [
    ['path', 'M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8'],
    ['path', 'M21 3v5h-5'],
  ],
  updateSpinner: [['path', 'M21.5 2v6h-6M21.34 15.57a10 10 0 1 1-.57-8.38l5.67-5.67']],
  bookOpen: [
    ['path', 'M4 19.5A2.5 2.5 0 0 1 6.5 17H20'],
    ['path', 'M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2z'],
  ],
  search: [
    ['circle', 11, 11, 8],
    ['line', 21, 21, 16.65, 16.65],
  ],
  zap: [['polygon', '13 2 3 14 12 14 11 22 21 10 12 10 13 2']],
  arrowUpDown: [
    ['path', 'm15 18-3 3-3-3'],
    ['path', 'M12 3v18'],
    ['path', 'm9 6 3-3 3 3'],
  ],
  type: [
    ['polyline', '4 7 4 4 20 4 20 7'],
    ['line', 9, 20, 15, 20],
    ['line', 12, 4, 12, 20],
  ],
  radio: [
    ['circle', 12, 12, 2],
    ['path', 'M16.24 7.76a6 6 0 0 1 0 8.49m-8.48-.01a6 6 0 0 1 0-8.49'],
    ['path', 'M19.07 4.93a10 10 0 0 1 0 14.14m-14.14 0a10 10 0 0 1 0-14.14'],
  ],
  signalBars: [
    ['path', 'M2 20h.01'],
    ['path', 'M7 20v-4'],
    ['path', 'M12 20v-8'],
    ['path', 'M17 20V4'],
  ],
  trash: [
    ['polyline', '3 6 5 6 21 6'],
    ['path', 'M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2'],
  ],
  downloadArrow: [
    ['polyline', '7 10 12 15 17 10'],
    ['line', 12, 15, 12, 3],
  ],
  uploadArrow: [
    ['polyline', '17 14 12 9 7 14'],
    ['line', 12, 9, 12, 21],
  ],
  downloadBox: [
    ['path', 'M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4'],
    ['polyline', '7 10 12 15 17 10'],
    ['line', 12, 15, 12, 3],
  ],
  uploadBox: [
    ['path', 'M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4'],
    ['polyline', '17 8 12 3 7 8'],
    ['line', 12, 3, 12, 15],
  ],
  monitor: [
    ['rect', 2, 3, 20, 14, 2, undefined],
    ['line', 8, 21, 16, 21],
    ['line', 12, 17, 12, 21],
  ],
  shuffle: [
    ['polyline', '16 3 21 3 21 8'],
    ['line', 4, 20, 21, 3],
    ['polyline', '21 16 21 21 16 21'],
    ['line', 15, 15, 21, 21],
    ['line', 4, 4, 9, 9],
  ],
  info: [
    ['circle', 12, 12, 10],
    ['line', 12, 16, 12, 12],
    ['line', 12, 8, 12.01, 8],
  ],
  alertCircle: [
    ['circle', 12, 12, 10],
    ['line', 12, 8, 12, 12],
    ['line', 12, 16, 12.01, 16],
  ],
  check: [['polyline', '20 6 9 17 4 12']],
  smartphone: [
    ['rect', 5, 2, 14, 20, 2, 2],
    ['line', 12, 18, 12.01, 18],
  ],
  save: [
    ['path', 'M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11l5 5v11a2 2 0 0 1-2 2z'],
    ['polyline', '17 21 17 13 7 13 7 21'],
    ['polyline', '7 3 7 8 15 8'],
  ],
  lock: [
    ['rect', 3, 11, 18, 11, 2, 2],
    ['path', 'm7 11V7a5 5 0 0 1 10 0v4'],
  ],
  copy: [
    ['rect', 8, 8, 14, 14, 2, 2],
    ['path', 'M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2'],
  ],
  wifi: [
    ['path', 'M5 12.55a11 11 0 0 1 14.08 0'],
    ['path', 'M1.42 9a16 16 0 0 1 21.16 0'],
    ['path', 'M8.53 16.11a6 6 0 0 1 6.95 0'],
    ['line', 12, 20, 12.01, 20],
  ],
  calendar: [
    ['rect', 3, 4, 18, 18, 2, 2],
    ['line', 16, 2, 16, 6],
    ['line', 8, 2, 8, 6],
    ['line', 3, 10, 21, 10],
  ],
  slash: [
    ['circle', 12, 12, 10],
    ['line', 4.93, 4.93, 19.07, 19.07],
  ],
  camera: [
    ['path', 'M23 19a2 2 0 0 1-2 2H3a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h4l2-3h6l2 3h4a2 2 0 0 1 2 2z'],
    ['circle', 12, 13, 4],
  ],
  folder: [['path', 'M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z']],
  checkCircle: [
    ['path', 'M22 11.08V12a10 10 0 1 1-5.93-9.14'],
    ['polyline', '22 4 12 14.01 9 11.01'],
  ],
  alertTriangle: [
    ['path', 'M10.29 3.86 1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0z'],
    ['line', 12, 9, 12, 13],
    ['line', 12, 17, 12.01, 17],
  ],
  xCircle: [
    ['circle', 12, 12, 10],
    ['line', 15, 9, 9, 15],
    ['line', 9, 9, 15, 15],
  ],
  edit: [
    ['path', 'M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7'],
    ['path', 'M18.5 2.5a2.12 2.12 0 0 1 3 3L12 15l-4 1 1-4z'],
  ],
  play: [['polygon', '6 3 20 12 6 21 6 3']],
} as const satisfies Record<string, readonly IconShape[]>;

export type IconName = keyof typeof ICON_SHAPES;

function shapeToSvgMarkup(shape: IconShape): string {
  switch (shape[0]) {
    case 'path':
      return `<path d="${shape[1]}"/>`;
    case 'circle':
      return `<circle cx="${shape[1]}" cy="${shape[2]}" r="${shape[3]}"/>`;
    case 'line':
      return `<line x1="${shape[1]}" y1="${shape[2]}" x2="${shape[3]}" y2="${shape[4]}"/>`;
    case 'polyline':
      return `<polyline points="${shape[1]}"/>`;
    case 'polygon':
      return `<polygon points="${shape[1]}"/>`;
    case 'rect': {
      const rx = shape[5] !== undefined ? ` rx="${shape[5]}"` : '';
      const ry = shape[6] !== undefined ? ` ry="${shape[6]}"` : '';
      return `<rect x="${shape[1]}" y="${shape[2]}" width="${shape[3]}" height="${shape[4]}"${rx}${ry}/>`;
    }
  }
}

export function iconSvg(name: IconName, size = 16, strokeWidth = 2): string {
  const inner = ICON_SHAPES[name].map(shapeToSvgMarkup).join('');
  return (
    `<svg class="icon" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" ` +
    `stroke="currentColor" stroke-width="${strokeWidth}" stroke-linecap="round" ` +
    `stroke-linejoin="round" aria-hidden="true" focusable="false">${inner}</svg>`
  );
}
