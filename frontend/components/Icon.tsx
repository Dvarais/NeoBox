import type { JSX } from 'preact';
import { ICON_SHAPES } from '../modules/icons';
import type { IconName, IconShape } from '../modules/icons';

export interface IconProps {
  name: IconName;
  size?: number;
  strokeWidth?: number;
  className?: string;
}

function renderShape(shape: IconShape, index: number): JSX.Element {
  switch (shape[0]) {
    case 'path':
      return <path key={index} d={shape[1]} />;
    case 'circle':
      return <circle key={index} cx={shape[1]} cy={shape[2]} r={shape[3]} />;
    case 'line':
      return <line key={index} x1={shape[1]} y1={shape[2]} x2={shape[3]} y2={shape[4]} />;
    case 'polyline':
      return <polyline key={index} points={shape[1]} />;
    case 'polygon':
      return <polygon key={index} points={shape[1]} />;
    case 'rect':
      return (
        <rect
          key={index}
          x={shape[1]}
          y={shape[2]}
          width={shape[3]}
          height={shape[4]}
          rx={shape[5]}
          ry={shape[6]}
        />
      );
  }
}

export function Icon({ name, size, strokeWidth = 2, className }: IconProps): JSX.Element {
  const shapes = ICON_SHAPES[name];
  return (
    <svg
      class={className}
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      stroke-width={strokeWidth}
      stroke-linecap="round"
      stroke-linejoin="round"
      aria-hidden="true"
      focusable="false"
    >
      {shapes.map(renderShape)}
    </svg>
  );
}
