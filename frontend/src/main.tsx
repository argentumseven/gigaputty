import { createRoot } from 'react-dom/client';
import { App } from './App';
import { boot } from './state';
import './styles.css';

// The terminal measures its font, so that has to be there first.
const fonts = ['400 13px "JetBrains Mono"', '700 13px "JetBrains Mono"', '500 13px Barlow', '600 13px Barlow'];
void Promise.all(fonts.map((f) => document.fonts.load(f)))
  .catch(() => {})
  .then(() => {
    createRoot(document.getElementById('root')!).render(<App />);
    return boot();
  });
