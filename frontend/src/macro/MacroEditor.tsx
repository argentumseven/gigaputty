import { useEffect, useLayoutEffect, useRef } from 'react';
import { patternWords } from '../regex/PatternEditor';
import { tokenColour, tokenise, tokenLabel, type Token } from './tokens';

/** Source of what is in the editor. */
function read(root: Node): string {
  let s = '';
  for (const n of root.childNodes) {
    if (n instanceof HTMLElement && n.dataset.src !== undefined) s += n.dataset.src;
    else if (n instanceof HTMLBRElement) s += n.dataset.soft ? '' : '\n';
    else if (n.nodeType === Node.TEXT_NODE) s += (n as Text).data.replace(/\u200b/g, '').replace(/\u00a0/g, ' ');
    else s += read(n);
  }
  return s;
}

/** Offset of the caret in the source, or null when it is elsewhere. */
function caret(root: HTMLElement): number | null {
  const sel = getSelection();
  if (!sel?.rangeCount || !root.contains(sel.focusNode)) return null;
  const r = document.createRange();
  r.setStart(root, 0);
  r.setEnd(sel.focusNode!, sel.focusOffset);
  const d = document.createElement('div');
  d.append(r.cloneContents());
  return read(d).length;
}

function place(root: HTMLElement, at: number) {
  let left = at;
  const r = document.createRange();
  r.selectNodeContents(root);
  r.collapse(false);
  for (const n of [...root.childNodes]) {
    const length = n instanceof HTMLElement ? (n.dataset.src?.length ?? 0) : read(Object.assign(document.createElement('i'), { textContent: n.textContent })).length;
    if (n.nodeType === Node.TEXT_NODE && left <= length) {
      const zero = (n as Text).data.startsWith('\u200b') ? 1 : 0;
      r.setStart(n, Math.min((n as Text).length, left + zero));
      r.collapse(true);
      break;
    }
    left -= length;
  }
  const sel = getSelection()!;
  sel.removeAllRanges();
  sel.addRange(r);
}

interface Props { value: string; onChange: (v: string) => void; selected: number | null; onSelect: (index: number | null) => void; caretRef: React.MutableRefObject<number> }

/**
 * The text of a macro. Tags are solid bubbles: a click selects one, typing or
 * pasting a tag turns it into a bubble. selected counts tokens.
 */
export function MacroEditor({ value, onChange, selected, onSelect, caretRef }: Props) {
  const box = useRef<HTMLDivElement>(null);
  const shown = useRef<string | null>(null);
  const history = useRef<{ list: string[]; at: number }>({ list: [value], at: 0 });
  const wanted = useRef<number | null>(null);

  const tokens = tokenise(value);
  const key = JSON.stringify([value, selected]);
  useLayoutEffect(() => {
    const el = box.current!;
    if (shown.current === key) return;
    const had = document.activeElement === el ? (wanted.current ?? caret(el)) : null;
    wanted.current = null;
    shown.current = key;
    el.replaceChildren(
      ...tokens.flatMap((t, i): Node[] => {
        if (t.kind === 'text') return [document.createTextNode(t.src)];
        const b = document.createElement('span');
        b.contentEditable = 'false';
        b.dataset.src = t.src;
        b.dataset.index = String(i);
        b.className = 'bubble small';
        b.title = t.src;
        b.style.background = `var(--${tokenColour[t.kind]})`;
        if (i === selected) b.style.outline = '2px solid var(--tink)';
        b.textContent = tokenLabel(t, patternWords);
        const out: Node[] = [b];
        const next: Token | undefined = tokens[i + 1];
        // A line of its own after Enter and around long waits, only to read it better.
        if (next && ((t.kind === 'key' && t.src === '\\r') || (t.kind === 'wait' && tokens[i + 1]?.kind !== 'wait'))) out.push(Object.assign(document.createElement('br'), {}));
        if (out[1]) (out[1] as HTMLElement).dataset.soft = '1';
        // Without text between bubbles there is no place for the caret.
        if (!next || next.kind !== 'text') out.push(document.createTextNode('\u200b'));
        return out;
      }),
    );
    if (tokens[0] && tokens[0].kind !== 'text') el.prepend(document.createTextNode('\u200b'));
    if (had !== null) place(el, had);
  });

  useEffect(() => {
    const f = () => {
      const c = caret(box.current!);
      if (c !== null) caretRef.current = c;
    };
    document.addEventListener('selectionchange', f);
    return () => document.removeEventListener('selectionchange', f);
  }, []);

  const change = (v: string, at: number, remember = true) => {
    wanted.current = at;
    caretRef.current = at;
    if (remember) {
      const h = history.current;
      h.list = [...h.list.slice(0, h.at + 1), v].slice(-200);
      h.at = h.list.length - 1;
    }
    shown.current = null;
    onChange(v);
  };
  const insert = (text: string) => {
    const el = box.current!;
    const sel = getSelection()!;
    if (!sel.isCollapsed) sel.deleteFromDocument();
    const at = caret(el) ?? value.length;
    const now = read(el);
    change(now.slice(0, at) + text + now.slice(at), at + text.length);
  };

  return (
    <div
      ref={box} contentEditable suppressContentEditableWarning role="textbox" aria-multiline="true" aria-label="Text to send" spellCheck={false} className="scr m macro"
      onInput={() => {
        const el = box.current!;
        change(read(el), caret(el) ?? 0);
      }}
      onKeyDown={(e) => {
        const mod = e.ctrlKey || e.metaKey;
        if (e.key === 'Enter') {
          e.preventDefault();
          insert('\\r');
        } else if (mod && (e.key.toLowerCase() === 'z' || e.key.toLowerCase() === 'y')) {
          e.preventDefault();
          const h = history.current;
          const to = h.at + (e.key.toLowerCase() === 'y' || e.shiftKey ? 1 : -1);
          if (h.list[to] === undefined) return;
          h.at = to;
          change(h.list[to], h.list[to].length, false);
        } else if (e.key === 'Backspace' && getSelection()?.isCollapsed) {
          // One press removes a whole bubble.
          const el = box.current!;
          const at = caret(el);
          let end = 0;
          for (const t of tokens) {
            end += t.src.length;
            if (end === at && t.kind !== 'text') {
              e.preventDefault();
              return change(value.slice(0, end - t.src.length) + value.slice(end), end - t.src.length);
            }
          }
        }
      }}
      onPaste={(e) => {
        e.preventDefault();
        insert(e.clipboardData.getData('text/plain').replace(/\r?\n/g, '\\r'));
      }}
      onCopy={(e) => {
        const r = getSelection()?.rangeCount ? getSelection()!.getRangeAt(0) : null;
        if (!r) return;
        const d = document.createElement('div');
        d.append(r.cloneContents());
        e.preventDefault();
        e.clipboardData.setData('text/plain', read(d));
      }}
      onClick={(e) => {
        const i = (e.target as HTMLElement).dataset?.index;
        onSelect(i === undefined ? null : +i);
      }}
    />
  );
}
