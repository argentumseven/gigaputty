import { createRoot } from 'react-dom/client';
import { App } from './App';
import { loadFont } from './fonts';
import { boot } from './state';
import './styles.css';

// A file that is dropped where nothing takes it would open in place of the window.
for (const kind of ['dragover', 'drop'] as const) window.addEventListener(kind, (e) => {
  if (e.defaultPrevented) return;
  e.preventDefault();
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'none';
});

// The terminal measures its font, so that has to be there first.
void Promise.all([loadFont(), document.fonts.load('500 13px Barlow'), document.fonts.load('600 13px Barlow')])
  .catch(() => {})
  .then(() => {
    createRoot(document.getElementById('root')!).render(<App />);
    return boot();
  });
