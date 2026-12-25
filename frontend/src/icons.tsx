// Line icons on a 16 by 16 grid.
const paths = {
  folder: 'M2 4h4l1.5 2H14v7H2z', plus: 'M8 3v10M3 8h10', search: 'M7 2.5a4.5 4.5 0 1 1 0 9 4.5 4.5 0 0 1 0-9zM10.5 10.5 14 14', x: 'M4 4l8 8M12 4l-8 8',
  files: 'M3 2h6l4 4v8H3zM9 2v4h4', tunnel: 'M1 8h5M10 8h5M6 5v6M10 5v6M6 8h4', eye: 'M1 8s2.5-4.5 7-4.5S15 8 15 8s-2.5 4.5-7 4.5S1 8 1 8zM8 6.2A1.8 1.8 0 1 1 8 9.8 1.8 1.8 0 0 1 8 6.2',
  script: 'M5 4 1.5 8 5 12M11 4l3.5 4-3.5 4', note: 'M3 2h10v12H3zM5.5 5.5h5M5.5 8h5M5.5 10.5h3', lock: 'M4 7.5h8V14H4zM5.5 7.5V5a2.5 2.5 0 0 1 5 0v2.5', unlock: 'M4 7.5h8V14H4zM5.5 7.5V5a2.5 2.5 0 0 1 4.8-1',
  split: 'M2 3h12v10H2zM8 3v10', fill: 'M2 3h12v10H2z', up: 'M8 13V3M4 7l4-4 4 4', down: 'M8 3v10M4 9l4 4 4-4', chev: 'M4 6l4 4 4-4', chevu: 'M4 10l4-4 4 4', chevr: 'M6 4l4 4-4 4',
  drag: 'M6 3v.01M10 3v.01M6 8v.01M10 8v.01M6 13v.01M10 13v.01', help: 'M8 1.8a6.2 6.2 0 1 1 0 12.4A6.2 6.2 0 0 1 8 1.8zM6.2 6.3a1.85 1.85 0 1 1 2.7 1.65c-.6.35-.9.7-.9 1.35M8 11.4v.1',
  again: 'M13 8a5 5 0 1 1-1.5-3.5M13 2v3h-3', menu: 'M2.5 4.5h11M2.5 8h11M2.5 11.500h11', edit: 'M3 13l.8-3L11 2.800l2.200 2.200L6 12.200z',
  server: 'M2.5 2.500h11v4.500h-11zM2.500 9h11v4.500h-11zM5 4.750v.01M5 11.250v.01',
  gear: 'M2 4.500h6M11 4.500h3M9.500 3v3M2 11.500h3M8 11.500h6M6.500 10v3',
  gauge: 'M2.500 12.500a6.200 6.200 0 1 1 11 0M8 9.500l2.800-3.800M8 9.500v.01',
  link: 'M8 5.500V2.500M8 13.500v-3M5.500 8h-3M13.500 8h-3M8 5.500a2.500 2.500 0 1 1 0 5 2.500 2.500 0 0 1 0-5zM8 1v1.500h.01M8 13.500V15M1 8h1.500M13.500 8H15',
  left: 'M2 3h12v10H2zM6 3v10M11.5 6l-2 2 2 2', right: 'M2 3h12v10H2zM10 3v10M4.5 6l2 2-2 2', bottom: 'M2 3h12v10H2zM2 9.5h12M6 5l2 2 2-2',
  check: 'M3 8.500l3.300 3.300L13 4.700', all: 'M2 2.500h5v4.500H2zM9 2.500h5v4.500H9zM2 9h5v4.500H2zM9 9h5v4.500H9z', copy: 'M5.500 5.500h8v8h-8zM10.500 5.500v-3h-8v8h3',
  clock: 'M8 2a6 6 0 1 0 .001 0M8 4.700V8.200l2.400 1.500',
  trash: 'M2.500 4.500h11M6 4.500V2.500h4v2M4 4.500l.6 9h6.800l.6-9M6.700 7v4M9.300 7v4', right2: 'M2 3h12v10H2zM8 3v10M11 6.300v3.400M9.300 8h3.400', below2: 'M2 2.500h12v11H2zM2 8h12M8 9.200v3.200M6.400 10.800h3.200',
  dropper: 'M9.500 4 12 6.500M8 5.500 3 10.500V13h2.500l5-5M8.700 3.200l4.100 4.100M10.200 4.700 12 2.900a1.300 1.300 0 0 1 1.900 1.900L12.200 6.500',
  bell: 'M4 11V7.200a4 4 0 0 1 8 0V11l1.300 1.500H2.700zM6.700 14.300h2.600', snippet: 'M2.500 3h11M2.500 6.500h11M2.500 10h6M11.500 9.500v4M9.500 11.500h4',
  key: 'M5.500 7a3 3 0 1 1 0 6 3 3 0 0 1 0-6zM7.700 7.800 13.500 2M10.500 5l2.200 2.200', shield: 'M8 1.800l5.200 2v4c0 3.200-2.200 5.400-5.200 6.500-3-1.100-5.200-3.300-5.200-6.500v-4z', open: 'M9.500 2.500h4v4M13.500 2.500 7.500 8.500M11.500 9.500v4h-9v-9h4',
};
export type Icon = keyof typeof paths;
export const Ic = ({ n, s = 16 }: { n: Icon; s?: number }) => (
  <svg aria-hidden="true" width={s} height={s} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth={n === 'drag' ? 2 : 1.4} strokeLinecap="round" strokeLinejoin="round" style={{ flex: 'none' }}>
    <path d={paths[n]} />
  </svg>
);
