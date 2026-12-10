import { describe, expect, it } from 'vitest';
import {
  applyHighlights,
  normalizeText,
  sha256,
  type Highlight,
} from './archiveHighlights';

function createDocument(): { doc: Document; root: HTMLElement } {
  const doc = document.implementation.createHTMLDocument();
  const root = doc.createElement('div');
  root.innerHTML = `
    <h1>Title</h1>
    <p>The quick brown fox jumps over the <strong>lazy</strong> dog.</p>
    <p>Another stable paragraph remains in the document.</p>
  `;
  doc.body.appendChild(root);
  return { doc, root };
}

describe('archive highlights', () => {
  it('normalizes repeated whitespace', () => {
    expect(normalizeText('  hello\n\tworld  ')).toBe('hello world');
  });

  it('applies and resolves text anchors after inline markup changes', async () => {
    const { doc, root } = createDocument();
    const highlight: Highlight = {
      id: 1,
      bookmarkId: 10,
      text: 'quick brown fox',
      anchorHash: 'hash',
      status: 'active',
      createdAt: '2026-01-01 00:00:00',
      anchor: {
        text: 'quick brown fox',
        prefix: 'The ',
        suffix: ' jumps over the lazy dog.',
        paragraphText: 'The quick brown fox jumps over the lazy dog.',
        paragraphHash: 'paragraph',
        startOffset: 4,
        endOffset: 19,
        locationLabel: 'p',
      },
    };

    highlight.anchor.paragraphHash = await sha256(
      highlight.anchor.paragraphText
    );
    const result = await applyHighlights(root, [highlight]);
    expect(result.active).toHaveLength(1);
    expect(result.invalid).toHaveLength(0);
    expect(doc.querySelector('mark.shiori-highlight')?.textContent).toBe(
      'quick brown fox'
    );
  });

  it('marks missing quotes invalid without removing the stored record', async () => {
    const { root } = createDocument();
    const highlight: Highlight = {
      id: 2,
      bookmarkId: 10,
      text: 'text that no longer exists',
      anchorHash: 'missing',
      status: 'active',
      createdAt: '2026-01-01 00:00:00',
      anchor: {
        text: 'text that no longer exists',
        prefix: '',
        suffix: '',
        paragraphText: 'old paragraph',
        paragraphHash: 'old',
        startOffset: 0,
        endOffset: 25,
        locationLabel: 'p',
      },
    };

    const result = await applyHighlights(root, [highlight]);
    expect(result.active).toHaveLength(0);
    expect(result.invalid).toHaveLength(1);
    expect(result.invalid[0].status).toBe('invalid');
  });

  it('marks a quote invalid when its paragraph fingerprint changes', async () => {
    const { root } = createDocument();
    const highlight: Highlight = {
      id: 3,
      bookmarkId: 10,
      text: 'lazy',
      anchorHash: 'changed-paragraph',
      status: 'active',
      createdAt: '2026-01-01 00:00:00',
      anchor: {
        text: 'lazy',
        prefix: 'jumps over the ',
        suffix: ' dog.',
        paragraphText: 'The quick brown fox jumps over the lazy dog.',
        paragraphHash: 'stale-paragraph-hash',
        startOffset: 35,
        endOffset: 39,
        locationLabel: 'p',
      },
    };

    const result = await applyHighlights(root, [highlight]);
    expect(result.active).toHaveLength(0);
    expect(result.invalid).toHaveLength(1);
  });

  it('keeps one thousand highlights in linear document processing', async () => {
    const doc = document.implementation.createHTMLDocument();
    const root = doc.createElement('div');
    const paragraphs = Array.from(
      { length: 1000 },
      (_, index) => `<p>Highlight sentence number ${index} in archive.</p>`
    );
    root.innerHTML = paragraphs.join('');
    doc.body.appendChild(root);

    const highlights: Highlight[] = Array.from({ length: 1000 }, (_, index) => ({
      id: index + 1,
      bookmarkId: 10,
      text: `sentence number ${index}`,
      anchorHash: `hash-${index}`,
      status: 'active',
      createdAt: '2026-01-01 00:00:00',
      anchor: {
        text: `sentence number ${index}`,
        prefix: `Highlight `,
        suffix: ' in archive.',
        paragraphText: `Highlight sentence number ${index} in archive.`,
        paragraphHash: `paragraph-${index}`,
        startOffset: 10,
        endOffset: 26 + String(index).length,
        locationLabel: 'p',
      },
    }));

    await Promise.all(
      highlights.map(async highlight => {
        highlight.anchor.paragraphHash = await sha256(
          highlight.anchor.paragraphText
        );
      })
    );
    const result = await applyHighlights(root, highlights);
    expect(result.active).toHaveLength(1000);
    expect(doc.querySelectorAll('mark.shiori-highlight')).toHaveLength(1000);
  });
});
