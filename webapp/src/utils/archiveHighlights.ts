export interface HighlightAnchor {
  text: string;
  prefix: string;
  suffix: string;
  paragraphText: string;
  paragraphHash: string;
  startOffset: number;
  endOffset: number;
  locationLabel: string;
}

export interface Highlight {
  id: number;
  bookmarkId: number;
  text: string;
  anchor: HighlightAnchor;
  anchorHash: string;
  status: 'active' | 'invalid';
  createdAt: string;
}

interface TextRange {
  sourceStart: number;
  sourceEnd: number;
  normalizedStart: number;
  normalizedEnd: number;
}

interface TextFragment {
  node: Text;
  normalizedStart: number;
  normalizedEnd: number;
  text: string;
  ranges: TextRange[];
}

interface NormalizedDocument {
  text: string;
  fragments: TextFragment[];
}

const CONTEXT_LENGTH = 120;
const BLOCK_SELECTOR =
  'p, h1, h2, h3, h4, h5, h6, blockquote, li, td, th, article, section';
const SKIP_SELECTOR = 'script, style, noscript, template';

export function normalizeText(value: string): string {
  return value.replace(/\s+/g, ' ').trim();
}

export async function sha256(value: string): Promise<string> {
  const data = new TextEncoder().encode(value);
  const digest = await crypto.subtle.digest('SHA-256', data);
  return Array.from(new Uint8Array(digest))
    .map(byte => byte.toString(16).padStart(2, '0'))
    .join('');
}

function isTextElement(element: Element): boolean {
  return !element.matches(SKIP_SELECTOR);
}

function textNodesUnder(root: Node): Text[] {
  const nodes: Text[] = [];
  const walker = root.ownerDocument.createTreeWalker(
    root,
    NodeFilter.SHOW_TEXT,
    {
      acceptNode(node: Text) {
        const parent = node.parentElement;
        if (!parent || !isTextElement(parent) || !node.nodeValue) {
          return NodeFilter.FILTER_REJECT;
        }
        return normalizeText(node.nodeValue)
          ? NodeFilter.FILTER_ACCEPT
          : NodeFilter.FILTER_REJECT;
      },
    }
  );

  let current = walker.nextNode();
  while (current) {
    nodes.push(current as Text);
    current = walker.nextNode();
  }
  return nodes;
}

function buildNormalizedDocument(root: HTMLElement): NormalizedDocument {
  const fragments: TextFragment[] = [];
  let text = '';
  let needSeparator = false;

  for (const node of textNodesUnder(root)) {
    const value = node.nodeValue || '';
    const ranges: TextRange[] = [];
    let fragmentText = '';
    let fragmentNormalizedStart = 0;
    let sourceStart = 0;
    let normalizedStart = 0;

    for (let index = 0; index < value.length; index++) {
      const char = value[index];
      const isWhitespace = /\s/.test(char);

      if (isWhitespace) {
        if (fragmentText && !fragmentText.endsWith(' ')) {
          ranges.push({
            sourceStart,
            sourceEnd: index,
            normalizedStart,
            normalizedEnd: normalizedStart + (index - sourceStart),
          });
          fragmentText += ' ';
          normalizedStart += index - sourceStart + 1;
        }
        needSeparator = true;
        continue;
      }

      if (!fragmentText) {
        sourceStart = index;
        fragmentNormalizedStart = text.length;
        normalizedStart = 0;
        if (needSeparator) {
          text += ' ';
          fragmentNormalizedStart += 1;
        }
      }

      if (fragmentText.endsWith(' ')) {
        sourceStart = index;
        normalizedStart = fragmentText.length;
      }

      fragmentText += char;
      text += char;
      needSeparator = false;
    }
    if (fragmentText) {
      needSeparator = true;
    }

    if (fragmentText.endsWith(' ')) {
      fragmentText = fragmentText.slice(0, -1);
    }
    if (!fragmentText) {
      continue;
    }

    const lastSourceEnd = value.length;
    if (
      !ranges.length ||
      ranges[ranges.length - 1].sourceEnd !== lastSourceEnd
    ) {
      ranges.push({
        sourceStart,
        sourceEnd: lastSourceEnd,
        normalizedStart,
        normalizedEnd: normalizedStart + (lastSourceEnd - sourceStart),
      });
    }

    fragments.push({
      node,
      normalizedStart: fragmentNormalizedStart,
      normalizedEnd: fragmentNormalizedStart + fragmentText.length,
      text: fragmentText,
      ranges,
    });
  }

  return { text, fragments };
}

function nearestBlock(node: Node): HTMLElement | null {
  let current: Node | null =
    node.nodeType === Node.ELEMENT_NODE
      ? (node as HTMLElement)
      : node.parentElement;
  while (current && current.nodeType === Node.ELEMENT_NODE) {
    const element = current as HTMLElement;
    if (element.matches(BLOCK_SELECTOR)) {
      return element;
    }
    current = element.parentElement;
  }
  return node.ownerDocument.body;
}

function locationLabel(block: HTMLElement): string {
  const blockName = block.tagName.toLowerCase();
  const heading = block.previousElementSibling?.matches('h1,h2,h3,h4,h5,h6')
    ? block.previousElementSibling
    : block.closest('section, article')?.querySelector('h1,h2,h3,h4,h5,h6');
  const headingText = heading?.textContent
    ? normalizeText(heading.textContent)
    : '';
  return headingText ? `${headingText} / ${blockName}` : blockName;
}

function sliceContext(text: string, start: number, end: number): {
  prefix: string;
  suffix: string;
} {
  return {
    prefix: text.slice(Math.max(0, start - CONTEXT_LENGTH), start),
    suffix: text.slice(end, end + CONTEXT_LENGTH),
  };
}

export async function anchorFromSelection(
  root: HTMLElement,
  selection: Selection
): Promise<HighlightAnchor | null> {
  if (!selection.rangeCount || selection.isCollapsed || !root.contains(selection.anchorNode)) {
    return null;
  }

  const range = selection.getRangeAt(0);
  const documentText = buildNormalizedDocument(root);
  const selectedText = normalizeText(range.toString());
  if (!selectedText) {
    return null;
  }

  const block = nearestBlock(range.commonAncestorContainer);
  const blockText = block ? buildNormalizedDocument(block) : documentText;
  const paragraphText = blockText.text;

  const start = findNearestOffset(
    documentText,
    range.startContainer,
    range.startOffset
  );
  const end = findNearestOffset(
    documentText,
    range.endContainer,
    range.endOffset
  );

  if (end <= start || documentText.text.slice(start, end) !== selectedText) {
    return null;
  }

  const paragraphStarts = findAll(documentText.text, paragraphText);
  const paragraphStart = paragraphStarts.find(
    candidate => candidate <= start && candidate + paragraphText.length >= end
  );
  if (paragraphStart === undefined) {
    return null;
  }

  const localIndex = start - paragraphStart;
  const context = sliceContext(documentText.text, start, end);

  return {
    text: selectedText,
    prefix: context.prefix,
    suffix: context.suffix,
    paragraphText,
    paragraphHash: await sha256(paragraphText),
    startOffset: localIndex,
    endOffset: localIndex + selectedText.length,
    locationLabel: block ? locationLabel(block) : '',
  };
}

function findAll(text: string, quote: string): number[] {
  const matches: number[] = [];
  let index = text.indexOf(quote);
  while (index >= 0) {
    matches.push(index);
    index = text.indexOf(quote, index + Math.max(1, quote.length));
  }
  return matches;
}

function scoreMatch(
  documentText: string,
  anchor: HighlightAnchor,
  start: number,
  paragraphStarts: number[]
): number {
  const end = start + anchor.text.length;
  const actualPrefix = documentText.slice(
    Math.max(0, start - anchor.prefix.length),
    start
  );
  const actualSuffix = documentText.slice(
    end,
    end + anchor.suffix.length
  );
  let score = 0;

  if (actualPrefix.endsWith(anchor.prefix)) score += 100;
  if (actualSuffix.startsWith(anchor.suffix)) score += 100;

  for (const paragraphStart of paragraphStarts) {
    const paragraphEnd = paragraphStart + anchor.paragraphText.length;
    if (start >= paragraphStart && end <= paragraphEnd) {
      score += 50;
      score -= Math.min(
        50,
        Math.abs(start - paragraphStart - anchor.startOffset)
      );
      break;
    }
  }

  return score;
}

function locateAnchor(
  documentText: NormalizedDocument,
  anchor: HighlightAnchor,
  occurrences: Map<string, number[]>,
  paragraphHashes: Map<string, string>
): { start: number; end: number } | null {
  const candidates =
    occurrences.get(anchor.text) || findAll(documentText.text, anchor.text);
  if (candidates.length === 0) {
    return null;
  }
  if (paragraphHashes.get(anchor.paragraphText) !== anchor.paragraphHash) {
    return null;
  }

  const paragraphStarts = findAll(documentText.text, anchor.paragraphText);
  let best = candidates[0];
  let bestScore = Number.NEGATIVE_INFINITY;
  for (const candidate of candidates) {
    const containsQuote = paragraphStarts.some(
      paragraphStart =>
        paragraphStart <= candidate &&
        paragraphStart + anchor.paragraphText.length >=
          candidate + anchor.text.length
    );
    if (!containsQuote) {
      continue;
    }

    const score = scoreMatch(
      documentText.text,
      anchor,
      candidate,
      paragraphStarts
    );
    if (score > bestScore) {
      bestScore = score;
      best = candidate;
    }
  }

  if (bestScore === Number.NEGATIVE_INFINITY) {
    return null;
  }
  return { start: best, end: best + anchor.text.length };
}

function resolvePoint(
  documentText: NormalizedDocument,
  offset: number
): { node: Text; offset: number } | null {
  for (const fragment of documentText.fragments) {
    if (offset > fragment.normalizedEnd) {
      continue;
    }

    const localOffset = offset - fragment.normalizedStart;
    for (const range of fragment.ranges) {
      if (localOffset < range.normalizedStart) {
        return { node: fragment.node, offset: range.sourceStart };
      }
      if (localOffset <= range.normalizedEnd) {
        return {
          node: fragment.node,
          offset:
            range.sourceStart +
            Math.max(0, localOffset - range.normalizedStart),
        };
      }
    }
  }
  return null;
}

function rangeFromLocation(
  documentText: NormalizedDocument,
  start: number,
  end: number
): Range | null {
  const startPoint = resolvePoint(documentText, start);
  const endPoint = resolvePoint(documentText, end);
  if (!startPoint || !endPoint) {
    return null;
  }

  const range = startPoint.node.ownerDocument.createRange();
  range.setStart(startPoint.node, startPoint.offset);
  range.setEnd(endPoint.node, endPoint.offset);
  return range;
}

function findNearestOffset(
  documentText: NormalizedDocument,
  container: Node,
  offset: number
): number {
  for (const fragment of documentText.fragments) {
    if (fragment.node === container) {
      for (const range of fragment.ranges) {
        const relativeOffset = offset - range.sourceStart;
        if (relativeOffset <= 0) {
          return fragment.normalizedStart + range.normalizedStart;
        }
        if (relativeOffset <= range.sourceEnd - range.sourceStart) {
          return (
            fragment.normalizedStart +
            range.normalizedStart +
            relativeOffset
          );
        }
      }
      return fragment.normalizedEnd;
    }

    if (container.contains(fragment.node)) {
      const nodeRange = container.ownerDocument.createRange();
      nodeRange.selectNodeContents(fragment.node);
      const endRange = container.ownerDocument.createRange();
      endRange.selectNodeContents(container);
      endRange.setEnd(container, offset);
      if (endRange.compareBoundaryPoints(Range.START_TO_END, nodeRange) <= 0) {
        return fragment.normalizedStart;
      }
    }
  }

  return documentText.text.length;
}

function wrapRange(doc: Document, range: Range, highlight: Highlight): void {
  const textNodes: Text[] = [];
  const walker = doc.createTreeWalker(
    doc.body,
    NodeFilter.SHOW_TEXT,
    {
      acceptNode(node: Text) {
        if (!node.parentElement || !isTextElement(node.parentElement)) {
          return NodeFilter.FILTER_REJECT;
        }
        return range.intersectsNode(node)
          ? NodeFilter.FILTER_ACCEPT
          : NodeFilter.FILTER_REJECT;
      },
    }
  );

  let current = walker.nextNode();
  while (current) {
    textNodes.push(current as Text);
    current = walker.nextNode();
  }

  for (const node of textNodes) {
    const start = range.startContainer === node ? range.startOffset : 0;
    const end =
      range.endContainer === node ? range.endOffset : (node.nodeValue || '').length;
    if (end <= start) {
      continue;
    }

    const nodeRange = doc.createRange();
    nodeRange.setStart(node, start);
    nodeRange.setEnd(node, end);
    const mark = doc.createElement('mark');
    mark.className = 'shiori-highlight';
    mark.dataset.highlightId = String(highlight.id);
    mark.title = highlight.anchor.locationLabel || highlight.text;
    nodeRange.surroundContents(mark);
  }
}

export function clearAppliedHighlights(doc: Document): void {
  doc.querySelectorAll('mark.shiori-highlight').forEach(mark => {
    const parent = mark.parentNode;
    if (!parent) {
      return;
    }
    while (mark.firstChild) {
      parent.insertBefore(mark.firstChild, mark);
    }
    parent.removeChild(mark);
  });
}

export interface ApplyHighlightsResult {
  active: Highlight[];
  invalid: Highlight[];
}

export async function applyHighlights(
  root: HTMLElement,
  highlights: Highlight[]
): Promise<ApplyHighlightsResult> {
  const doc = root.ownerDocument;
  clearAppliedHighlights(doc);

  const documentText = buildNormalizedDocument(root);
  const occurrences = new Map(
    highlights.map(highlight => [
      highlight.anchor.text,
      findAll(documentText.text, highlight.anchor.text),
    ])
  );
  const uniqueParagraphs = Array.from(
    new Set(highlights.map(highlight => highlight.anchor.paragraphText))
  );
  const paragraphHashes = new Map<string, string>();
  await Promise.all(
    uniqueParagraphs.map(async paragraph => {
      paragraphHashes.set(paragraph, await sha256(paragraph));
    })
  );

  const active: Highlight[] = [];
  const invalid: Highlight[] = [];

  for (const highlight of highlights) {
    const location = locateAnchor(
      documentText,
      highlight.anchor,
      occurrences,
      paragraphHashes
    );
    if (!location) {
      if (highlight.status === 'invalid') {
        invalid.push(highlight);
      } else {
        invalid.push({ ...highlight, status: 'invalid' });
      }
      continue;
    }

    const range = rangeFromLocation(documentText, location.start, location.end);
    if (!range) {
      if (highlight.status === 'invalid') {
        invalid.push(highlight);
      } else {
        invalid.push({ ...highlight, status: 'invalid' });
      }
      continue;
    }

    wrapRange(doc, range, highlight);
    active.push({ ...highlight, status: 'active' });
  }

  return { active, invalid };
}
