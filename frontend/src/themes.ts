// The built-in window themes and the colour model of custom ones.

/** id, name, description */
export const themes: [string, string, string][] = [
['faceplate','Faceplate','Powder-coated steel, vents and link lights'],
['graphite','Graphite','Flat and quiet'],
['blueprint','Blueprint','Drafting lines on a grid'],
['phosphor','Phosphor','Green tube by night, greenbar paper by day'],
['glass','Glass','Frosted panels over a backdrop'],
['copper','Copper','Warm metal with patina'],
['classic','Classic','Bevels and title bars'],
['contrast','High contrast','Maximum legibility']];

/** Variables for dark, light and both. */
export const themeVars: Record<string, [string, string, string]> = {
faceplate:[`--bg:#0d0f12;--tex:radial-gradient(circle at 4px 4px,rgba(255,255,255,.075) 1.2px,transparent 1.7px);--bar:linear-gradient(#30353c,#1e2227);--side:linear-gradient(#1f2328,#191c20);--th:linear-gradient(#272b31,#1e2126);--thf:linear-gradient(#374049,#262d34);--thi:#f3f6f8;--raise:linear-gradient(#3a4048,#282d33);--field:#101215;--line:#3a4149;--ink:#eceff1;--sub:#a6afb8;--acc:#62c6ee;--fill:linear-gradient(#1f7ea6,#165f82);--on:#fff;--sel:#1f3f4e;--sh:inset 0 1px 0 rgba(255,255,255,.13),0 1px 2px rgba(0,0,0,.6);--edge:0 0 0 1px #2c3239,inset 0 1px 0 rgba(255,255,255,.07),0 6px 16px rgba(0,0,0,.45);--focus:0 0 0 1.5px #62c6ee,0 0 26px rgba(98,198,238,.33)`,
`--bg:#b9bfbf;--tex:radial-gradient(circle at 4px 4px,rgba(20,30,34,.22) 1.2px,transparent 1.7px);--bar:linear-gradient(#fbfcfb,#dde1e0);--side:linear-gradient(#f4f6f5,#e6e9e8);--th:linear-gradient(#eff1f0,#dfe3e2);--thf:linear-gradient(#ffffff,#d5e6ec);--thi:#10181c;--raise:linear-gradient(#ffffff,#e3e7e6);--field:#ffffff;--line:#b3bbbb;--ink:#161c1f;--sub:#48545a;--acc:#0c6f98;--fill:linear-gradient(#127ba4,#0b5f83);--on:#fff;--sel:#c6e2ec;--sh:inset 0 1px 0 #fff,0 1px 2px rgba(20,30,34,.3);--edge:0 0 0 1px #9ea8a8,0 5px 14px rgba(20,30,34,.22);--focus:0 0 0 2px #0c7fae,0 0 22px rgba(12,127,174,.35)`,
`--r:7px;--gap:9px;--ts:8px 8px;--ui:'Barlow',system-ui,sans-serif`],
graphite:[`--bg:#141618;--tex:none;--bar:#1d2023;--side:#1b1e21;--th:#212427;--thf:#2b3035;--thi:#fff;--raise:#2a2e33;--field:#121416;--line:#33383d;--ink:#e6e8ea;--sub:#a3aab2;--acc:#8ab8ff;--fill:#2b66c4;--on:#fff;--sel:#263a57;--sh:none;--edge:0 0 0 1px #2b2f34;--focus:0 0 0 1.5px #8ab8ff`,
`--bg:#dfe2e5;--tex:none;--bar:#f7f8f9;--side:#f3f4f6;--th:#eceef0;--thf:#ffffff;--thi:#111;--raise:#ffffff;--field:#ffffff;--line:#c8cdd2;--ink:#1c1f23;--sub:#525a63;--acc:#1f5fc4;--fill:#1f5fc4;--on:#fff;--sel:#d6e4f8;--sh:none;--edge:0 0 0 1px #c5cad0;--focus:0 0 0 2px #1f5fc4`,
`--r:5px;--gap:6px;--ts:auto;--ui:'Barlow',system-ui,sans-serif`],
blueprint:[`--bg:#0b2b54;--tex:linear-gradient(rgba(200,225,255,.085) 1px,transparent 1px),linear-gradient(90deg,rgba(200,225,255,.085) 1px,transparent 1px);--bar:rgba(9,34,68,.72);--side:rgba(9,34,68,.82);--th:transparent;--thf:#dceaff;--thi:#0b2b54;--raise:rgba(255,255,255,.07);--field:#082143;--line:rgba(196,222,255,.55);--ink:#eef5ff;--sub:#b4cdec;--acc:#ffe08a;--fill:#dceaff;--on:#0b2b54;--sel:rgba(220,234,255,.22);--sh:none;--edge:0 0 0 1px rgba(196,222,255,.6);--focus:0 0 0 2px #ffffff`,
`--bg:#eef4fb;--tex:linear-gradient(rgba(40,95,170,.14) 1px,transparent 1px),linear-gradient(90deg,rgba(40,95,170,.14) 1px,transparent 1px);--bar:rgba(255,255,255,.8);--side:rgba(255,255,255,.86);--th:transparent;--thf:#1b57a8;--thi:#fff;--raise:#ffffff;--field:#ffffff;--line:#5f8cc6;--ink:#0f305c;--sub:#3d5f8c;--acc:#1b57a8;--fill:#1b57a8;--on:#fff;--sel:#d0e2f8;--sh:none;--edge:0 0 0 1px #5f8cc6;--focus:0 0 0 2px #1b57a8`,
`--r:0px;--gap:12px;--ts:20px 20px;--ui:'JetBrains Mono',ui-monospace,monospace`],
phosphor:[`--bg:#030704;--tex:repeating-linear-gradient(rgba(120,255,160,.07) 0 1px,transparent 1px 3px);--bar:#06110a;--side:#050d08;--th:#08170d;--thf:#8dffa9;--thi:#04140a;--raise:#0b1f12;--field:#030704;--line:#23643a;--ink:#a9ffbd;--sub:#6fcf8a;--acc:#c9ffd5;--fill:#8dffa9;--on:#04140a;--sel:#123f22;--sh:none;--edge:0 0 0 1px #23643a;--focus:0 0 0 1.5px #8dffa9,0 0 28px rgba(110,255,150,.35)`,
`--bg:#e9f3e4;--tex:repeating-linear-gradient(#cfe5c8 0 24px,#f3f9ef 24px 48px);--bar:#fbfdf9;--side:#fbfdf9;--th:#dcecd6;--thf:#2b6b3b;--thi:#fff;--raise:#fff;--field:#fff;--line:#9fc09a;--ink:#16291a;--sub:#446049;--acc:#1f6b34;--fill:#1f6b34;--on:#fff;--sel:#cfe8c9;--sh:none;--edge:0 0 0 1px #8fb58b;--focus:0 0 0 2px #1f6b34`,
`--r:0px;--gap:8px;--ts:auto;--ui:'JetBrains Mono',ui-monospace,monospace`],
glass:[`--bg:#0a1b22;--tex:radial-gradient(60% 80% at 12% 8%,#0f6a6a 0,transparent 70%),radial-gradient(55% 75% at 92% 18%,#6b2f55 0,transparent 70%),radial-gradient(70% 70% at 60% 105%,#b1592f 0,transparent 65%);--bar:rgba(14,20,26,.5);--side:rgba(14,20,26,.55);--th:rgba(255,255,255,.05);--thf:rgba(255,255,255,.17);--thi:#fff;--raise:rgba(255,255,255,.11);--field:rgba(0,0,0,.32);--line:rgba(255,255,255,.17);--ink:#f3f6f7;--sub:#c3cdd3;--acc:#a5ecdc;--fill:#1f7467;--on:#fff;--sel:rgba(165,236,220,.22);--sh:inset 0 1px 0 rgba(255,255,255,.14);--edge:0 0 0 1px rgba(255,255,255,.14),0 14px 34px rgba(0,0,0,.4);--focus:0 0 0 1.5px #a5ecdc,0 14px 40px rgba(0,0,0,.5)`,
`--bg:#dfe9ea;--tex:radial-gradient(60% 80% at 10% 5%,#a8ded8 0,transparent 70%),radial-gradient(55% 75% at 95% 15%,#e6c6dc 0,transparent 70%),radial-gradient(70% 70% at 60% 105%,#f7cfae 0,transparent 65%);--bar:rgba(255,255,255,.6);--side:rgba(255,255,255,.66);--th:rgba(255,255,255,.45);--thf:rgba(255,255,255,.95);--thi:#10181d;--raise:rgba(255,255,255,.85);--field:rgba(255,255,255,.85);--line:rgba(20,50,60,.2);--ink:#14202a;--sub:#40505c;--acc:#11695d;--fill:#11695d;--on:#fff;--sel:rgba(17,105,93,.16);--sh:0 1px 2px rgba(20,50,60,.15);--edge:0 0 0 1px rgba(255,255,255,.7),0 12px 30px rgba(20,50,60,.18);--focus:0 0 0 2px #1a8d7d,0 12px 34px rgba(20,50,60,.25)`,
`--r:14px;--gap:12px;--ts:auto;--ui:'Barlow',system-ui,sans-serif`],
copper:[`--bg:#120d0a;--tex:linear-gradient(115deg,rgba(255,190,140,.06) 0 25%,transparent 25% 50%,rgba(255,190,140,.06) 50% 75%,transparent 75%);--bar:linear-gradient(#4a3022,#2c1c14);--side:linear-gradient(#261a13,#1d140f);--th:linear-gradient(#33231a,#261a13);--thf:linear-gradient(#a05c36,#6d3b21);--thi:#fff6ee;--raise:linear-gradient(#4d3426,#36241a);--field:#15100c;--line:#66462f;--ink:#f6ebe2;--sub:#ccb4a2;--acc:#74d6bd;--fill:linear-gradient(#2c8370,#1f6556);--on:#fff;--sel:#1f463d;--sh:inset 0 1px 0 rgba(255,205,165,.2);--edge:0 0 0 1px #553923,0 6px 16px rgba(0,0,0,.5);--focus:0 0 0 1.5px #e2935f,0 0 24px rgba(226,147,95,.3)`,
`--bg:#cbb5a4;--tex:linear-gradient(115deg,rgba(255,255,255,.2) 0 25%,transparent 25% 50%,rgba(255,255,255,.2) 50% 75%,transparent 75%);--bar:linear-gradient(#fbf4ee,#ecdccf);--side:linear-gradient(#faf5f0,#f1e6dc);--th:linear-gradient(#f3e8df,#e6d5c7);--thf:linear-gradient(#b46a42,#8a4a2b);--thi:#fff;--raise:linear-gradient(#ffffff,#f0e4d9);--field:#fffdfb;--line:#c3a48d;--ink:#2a1a10;--sub:#694c39;--acc:#146051;--fill:#1b6a5a;--on:#fff;--sel:#cde6de;--sh:inset 0 1px 0 #fff;--edge:0 0 0 1px #b08d74,0 5px 14px rgba(80,45,20,.2);--focus:0 0 0 2px #9a5431`,
`--r:4px;--gap:8px;--ts:6px 6px;--ui:'Barlow',system-ui,sans-serif`],
classic:[`--bg:#1d2b33;--tex:none;--bar:#3b3f45;--side:#33373c;--th:#4a4f56;--thf:linear-gradient(90deg,#0f4c8f,#4a86c4);--thi:#fff;--raise:#454a51;--field:#1c1e21;--line:#1b1d20;--ink:#f0f1f2;--sub:#c0c5cb;--acc:#8fc3ff;--fill:#1f5a9d;--on:#fff;--sel:#1f5a9d;--sh:inset 1px 1px 0 #6d747d,inset -1px -1px 0 #22252a;--edge:inset 1px 1px 0 #6d747d,inset -1px -1px 0 #202327,0 0 0 1px #131518;--focus:inset 1px 1px 0 #7d858f,inset -1px -1px 0 #202327,0 0 0 1px #000`,
`--bg:#3f7f80;--tex:none;--bar:#d2d0c8;--side:#d2d0c8;--th:#a9a7a0;--thf:linear-gradient(90deg,#0a2a72,#6aa0de);--thi:#fff;--raise:#d8d6ce;--field:#fff;--line:#8a8880;--ink:#111;--sub:#3b3a36;--acc:#0a2a72;--fill:#0a2a72;--on:#fff;--sel:#b9cbe8;--sh:inset 1px 1px 0 #fff,inset -1px -1px 0 #807e77,0 0 0 1px #5c5a55;--edge:inset 1px 1px 0 #fff,inset -1px -1px 0 #807e77,0 0 0 1px #45443f;--focus:inset 1px 1px 0 #fff,inset -1px -1px 0 #807e77,0 0 0 1px #000`,
`--r:0px;--gap:6px;--ts:auto;--ui:Tahoma,'Barlow',system-ui,sans-serif`],
contrast:[`--bg:#000;--tex:none;--bar:#000;--side:#000;--th:#000;--thf:#ffe600;--thi:#000;--raise:#000;--field:#000;--line:#fff;--ink:#fff;--sub:#e4e4e4;--acc:#ffe600;--fill:#ffe600;--on:#000;--sel:#4a4300;--sh:none;--edge:0 0 0 1px #fff;--focus:0 0 0 3px #ffe600`,
`--bg:#fff;--tex:none;--bar:#fff;--side:#fff;--th:#fff;--thf:#0029b8;--thi:#fff;--raise:#fff;--field:#fff;--line:#000;--ink:#000;--sub:#222;--acc:#0029b8;--fill:#0029b8;--on:#fff;--sel:#cfd9ff;--sh:none;--edge:0 0 0 1px #000;--focus:0 0 0 3px #0029b8`,
`--r:2px;--gap:9px;--ts:auto;--ui:'Barlow',system-ui,sans-serif`]};

export type Mode = 'dark' | 'light';
type Named = [key: string, label: string];
type Coloured = [key: string, label: string, dark: string, light: string];

export const windowColours: Named[] = [['bg','Backdrop'],['bar','Top and status bar'],['side','Panels'],['th','Title bar'],['thf','Title bar, focused'],['thi','Title text, focused'],['raise','Buttons'],['field','Input fields'],['fill','Main button, active tab'],['on','Text on main button'],['sel','Selected row'],['ink','Text'],['sub','Secondary text'],['line','Lines'],['edge','Tile border'],['focus','Focused tile border'],['acc','Accent']];
export const terminalColours: Coloured[] = [['term','Background','#0b0d0f','#fdfdfb'],['tink','Text','#e6e8ea','#1a1d20'],['cur','Cursor','#62c6ee','#0c6f98'],['curt','Text under cursor','#0b0d0f','#ffffff'],['selb','Selection','#264f6b','#b9dcec'],['find','Search match','#6b5200','#ffe28a']];
export const ansiColours: Coloured[] = ([['Black','#1c2126','#24292e'],['Red','#ff7b72','#c0261c'],['Green','#7ee787','#1a7f37'],['Yellow','#f2cc60','#8a5a00'],['Blue','#79c0ff','#0550ae'],['Magenta','#d2a8ff','#6639ba'],['Cyan','#56d4dd','#0b6e75'],['White','#c9d1d9','#57606a'],['Bright black','#6e7681','#6e7781'],['Bright red','#ffa198','#a40e26'],['Bright green','#a5f0ac','#116329'],['Bright yellow','#ffe08a','#6b4500'],['Bright blue','#a5d6ff','#033d8b'],['Bright magenta','#e2c5ff','#512a97'],['Bright cyan','#8eeaf0','#064f55'],['Bright white','#ffffff','#0d1117']] as [string, string, string][]).map(([n, d, l], i) => ['a' + i, n, d, l]);
export const markerColours: Coloured[] = [['prod','Production marker','#c4232f','#c4232f'],['crit1','Criticality, low','#58b4cc','#3fa9c4'],['crit2','Criticality, medium','#e3bd4e','#e0ae22'],['crit3','Criticality, high','#f0963a','#ec8a26'],['crit4','Criticality, critical','#f1613f','#e8552f'],['bcast','Broadcast marker','#e0a100','#b87a00'],['up','Connected','#7ee787','#1a7f37'],['alert','Needs attention','#f2cc60','#8a5a00']];

const split = (s: string) =>
  Object.fromEntries(s.split(/;(?=--)/).map((x) => [x.slice(2, x.indexOf(':')), x.slice(x.indexOf(':') + 1)] as const));

/** The average colour of a surface, which may be a gradient. */
function base(v: string): string {
  const m = [...v.matchAll(/#([0-9a-f]{6}|[0-9a-f]{3})\b/gi)].map((x) => (x[1].length === 3 ? [...x[1]].map((c) => c + c).join('') : x[1]));
  const hex = (n: number) => Math.round(n).toString(16).padStart(2, '0');
  if (!m.length) {
    const r = v.match(/rgba?\((\d+),(\d+),(\d+)/);
    return r ? '#' + r.slice(1).map((n) => hex(+n)).join('') : '#808080';
  }
  const k = m.slice(0, 2);
  return '#' + [0, 2, 4].map((i) => hex(k.reduce((a, h) => a + parseInt(h.slice(i, i + 2), 16), 0) / k.length)).join('');
}

const surfaces = ['bar', 'side', 'th', 'thf', 'raise', 'fill'];

export interface Shape { r: number; gap: number; bw: number; fw: number; sh: number }
export const shapeRange: [keyof Shape, string, number, number, string][] = [
  ['r', 'Corners', 0, 16, 'px'], ['gap', 'Gaps', 0, 18, 'px'], ['bw', 'Border', 0, 4, 'px'], ['fw', 'Focused border', 1, 5, 'px'], ['sh', 'Shading', 0, 16, '%'],
];

/** A theme made in the appearance editor. Colours are [dark, light]. */
export interface CustomTheme {
  id: string;
  name: string;
  from: string;
  colours: Record<string, [string, string]>;
  shape: Partial<Shape>;
  backdrop?: 'none' | 'dots' | 'grid' | 'scan';
  glow?: boolean;
}

/** The starting point of the editor: one plain colour per surface of a built-in theme. */
export function plainOf(id: string): { colours: Record<string, [string, string]>; shape: Shape; backdrop: 'none' | 'dots' | 'grid' | 'scan'; glow: boolean } {
  const T = themeVars[id] ?? themeVars.faceplate;
  const both = split(T[2]);
  const modes = [split(T[0]), split(T[1])];
  const get = (o: Record<string, string>, k: string) => {
    if (k !== 'edge' && k !== 'focus') return base(o[k]);
    const ring = o[k].match(/0 0 0 [\d.]+px ([^,]+(?:\([^)]*\))?)/);
    return base(ring ? ring[1] : o[k]);
  };
  const colours = Object.fromEntries(windowColours.map(([k]) => [k, [get(modes[0], k), get(modes[1], k)] as [string, string]]));
  for (const [k, , d, l] of [...terminalColours, ...ansiColours, ...markerColours]) colours[k] = [d, l];
  return {
    colours,
    shape: { r: parseInt(both.r), gap: parseInt(both.gap), bw: 1, fw: 2, sh: /gradient/.test(modes[0].bar) ? 8 : 0 },
    backdrop: ({ faceplate: 'dots', blueprint: 'grid', phosphor: 'scan' } as const)[id as 'faceplate'] ?? 'none',
    glow: ['faceplate', 'phosphor', 'copper'].includes(id),
  };
}

export type Palette = { name: string; label: string; dark: string; light: string }[];

/** CSS variables of a theme in one mode. */
export function themeStyle(id: string, custom: CustomTheme[], mode: Mode, term: Mode, palette: Palette): Record<string, string> {
  const own = custom.find((c) => c.id === id);
  const from = own?.from ?? (themeVars[id] ? id : 'faceplate');
  const i = mode === 'dark' ? 0 : 1;
  const t = term === 'dark' ? 0 : 1;
  const plain = plainOf(from);
  const colours = { ...plain.colours, ...own?.colours };
  const v: Record<string, string> = {};
  if (!own) {
    for (const [k, x] of Object.entries({ ...split(themeVars[from][2]), ...split(themeVars[from][i]) })) v['--' + k] = x;
  } else {
    const s = { ...plain.shape, ...own.shape };
    const c = (k: string) => colours[k][i];
    for (const [k] of windowColours) v['--' + k] = c(k);
    if (s.sh) for (const k of surfaces) v['--' + k] = `linear-gradient(color-mix(in srgb,${c(k)},white ${s.sh}%),color-mix(in srgb,${c(k)},black ${s.sh}%))`;
    const o = mode === 'dark' ? 'rgba(255,255,255,.08)' : 'rgba(20,30,34,.2)';
    v['--tex'] = {
      none: 'none', dots: `radial-gradient(circle at 4px 4px,${o} 1.2px,transparent 1.7px)`,
      grid: `linear-gradient(${o} 1px,transparent 1px),linear-gradient(90deg,${o} 1px,transparent 1px)`,
      scan: `repeating-linear-gradient(${o} 0 1px,transparent 1px 3px)`,
    }[own.backdrop ?? plain.backdrop];
    v['--ts'] = (own.backdrop ?? plain.backdrop) === 'grid' ? '20px 20px' : (own.backdrop ?? plain.backdrop) === 'dots' ? '8px 8px' : 'auto';
    v['--r'] = s.r + 'px';
    v['--gap'] = s.gap + 'px';
    v['--edge'] = `0 0 0 ${s.bw}px ${c('edge')}`;
    v['--focus'] = `0 0 0 ${s.fw}px ${c('focus')}` + (own.glow ?? plain.glow ? `,0 0 22px color-mix(in srgb,${c('focus')} 45%,transparent)` : '');
    v['--sh'] = 'none';
    v['--ui'] = split(themeVars[from][2]).ui;
  }
  for (const [k] of [...terminalColours, ...ansiColours]) v['--' + k] = colours[k][t];
  for (const [k] of markerColours) v['--' + k] = colours[k][i];
  for (const p of palette) v['--' + p.name] = p[term];
  return v;
}

/** Colours for the terminal itself. */
export function xtermTheme(id: string, custom: CustomTheme[], term: Mode) {
  const own = custom.find((c) => c.id === id);
  const colours = { ...plainOf(own?.from ?? id).colours, ...own?.colours };
  const c = (k: string) => colours[k][term === 'dark' ? 0 : 1];
  const names = ['black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white', 'brightBlack', 'brightRed', 'brightGreen', 'brightYellow', 'brightBlue', 'brightMagenta', 'brightCyan', 'brightWhite'];
  return {
    background: c('term'), foreground: c('tink'), cursor: c('cur'), cursorAccent: c('curt'), selectionBackground: c('selb'), selectionInactiveBackground: c('selb'),
    ...Object.fromEntries(names.map((n, i) => [n, c('a' + i)])),
  };
}
