import { createRoot } from 'react-dom/client';
import { App } from './App';
import { loadFont } from './fonts';
import { boot } from './state';
import './styles.css';

// The terminal measures its font, so that has to be there first.
void Promise.all([loadFont(), document.fonts.load('500 13px Barlow'), document.fonts.load('600 13px Barlow')])
  .catch(() => {})
  .then(() => {
    createRoot(document.getElementById('root')!).render(<App />);
    return boot();
  });
