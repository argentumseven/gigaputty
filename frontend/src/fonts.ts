// The fonts that come with the program. The browser loads a file when its font is used.
import '@fontsource/jetbrains-mono/400.css';
import '@fontsource/jetbrains-mono/700.css';
import '@fontsource/cascadia-code/400.css';
import '@fontsource/cascadia-code/700.css';
import '@fontsource/fira-code/400.css';
import '@fontsource/fira-code/700.css';
import '@fontsource/source-code-pro/400.css';
import '@fontsource/source-code-pro/700.css';
import '@fontsource/ibm-plex-mono/400.css';
import '@fontsource/ibm-plex-mono/700.css';
import '@fontsource/roboto-mono/400.css';
import '@fontsource/roboto-mono/700.css';
import '@fontsource/ubuntu-mono/400.css';
import '@fontsource/ubuntu-mono/700.css';
import '@fontsource/inconsolata/400.css';
import '@fontsource/inconsolata/700.css';
import '@fontsource/geist-mono/400.css';
import '@fontsource/geist-mono/700.css';
import '@fontsource/commit-mono/400.css';
import '@fontsource/commit-mono/700.css';
import '@fontsource/space-mono/400.css';
import '@fontsource/space-mono/700.css';
import '@fontsource/barlow/500.css';
import '@fontsource/barlow/600.css';
import '@fontsource/barlow/700.css';
import '@fontsource/inter/500.css';
import '@fontsource/inter/600.css';
import '@fontsource/inter/700.css';
import '@fontsource/ibm-plex-sans/500.css';
import '@fontsource/ibm-plex-sans/600.css';
import '@fontsource/ibm-plex-sans/700.css';
import '@fontsource/atkinson-hyperlegible/400.css';
import '@fontsource/atkinson-hyperlegible/700.css';

export const terminalFonts = ['JetBrains Mono', 'Cascadia Code', 'Fira Code', 'Source Code Pro', 'IBM Plex Mono', 'Roboto Mono', 'Ubuntu Mono', 'Inconsolata', 'Geist Mono', 'Commit Mono', 'Space Mono'];
export const windowFonts: [id: string, name: string, css: string][] = [['', 'Barlow', "'Barlow'"], ['inter', 'Inter', "'Inter'"], ['plex', 'IBM Plex Sans', "'IBM Plex Sans'"], ['atkinson', 'Atkinson Hyperlegible, easy to read', "'Atkinson Hyperlegible'"], ['system', 'The font of the system', 'system-ui']];
export const windowFont = (id?: string) => `${(windowFonts.find((f) => f[0] === (id ?? '')) ?? windowFonts[0])[2]},system-ui,sans-serif`;

const quoted = (name: string) => `"${name.replace(/["\\]/g, '')}"`;
export const fontStack = (name?: string) => `${quoted(name || terminalFonts[0])}, ui-monospace, Consolas, Menlo, "DejaVu Sans Mono", monospace`;
/** Loads a font, so that a terminal can measure it. */
export const loadFont = (name?: string) => Promise.all([400, 700].map((w) => document.fonts.load(`${w} 13px ${quoted(name || terminalFonts[0])}`))).catch(() => []);
