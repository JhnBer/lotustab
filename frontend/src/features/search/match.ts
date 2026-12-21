type Range = [from: number, to: number];

/**
 * Fuzzy match, like SQL completion: an exact piece of the text, or all letters of
 * the query in order with gaps ("tablpw" finds "tablepaw"). Null when neither fits.
 */
export function fuzzyRanges(text: string, query: string): Range[] | null {
  const folded = text.toLowerCase();
  const exact = query.trim().toLowerCase();
  const at = folded.indexOf(exact);
  if (at >= 0) {
    return [[at, at + exact.length]];
  }
  const letters = exact.replace(/\s+/g, "");
  // Two letters with a gap match almost anything, so the text must start with the first one.
  if (letters.length < 3 && !folded.startsWith(letters.charAt(0))) {
    return null;
  }
  let end = 0;
  for (const letter of letters) {
    const next = folded.indexOf(letter, end);
    if (next < 0) {
      return null;
    }
    end = next + letter.length;
  }
  // Walk back from the end of the match: the letters come out closer together.
  const ranges: Range[] = [];
  let to = end;
  for (const letter of [...letters].reverse()) {
    const from = folded.lastIndexOf(letter, to - letter.length);
    const next = ranges[0];
    if (next && next[0] === from + letter.length) {
      next[0] = from;
    } else {
      ranges.unshift([from, from + letter.length]);
    }
    to = from;
  }
  return ranges;
}

/** Splits text into matched and unmatched pieces for highlighting. */
export function matchParts(text: string, query: string): { text: string; match: boolean }[] {
  const parts: { text: string; match: boolean }[] = [];
  let at = 0;
  for (const [from, to] of (query.trim() && fuzzyRanges(text, query)) || []) {
    parts.push({ text: text.slice(at, from), match: false }, { text: text.slice(from, to), match: true });
    at = to;
  }
  parts.push({ text: text.slice(at), match: false });
  return parts.filter((part) => part.text);
}

/** Keeps matching items: fewest gaps first, then the earliest match, then the shortest text. */
export function rank<T>(items: T[], query: string, text: (item: T) => string): T[] {
  if (!query.trim()) {
    return items;
  }
  return items
    .flatMap((item) => {
      const value = text(item);
      const ranges = fuzzyRanges(value, query);
      return ranges ? [{ item, gaps: ranges.length, at: ranges[0]![0], length: value.length }] : [];
    })
    .sort((a, b) => a.gaps - b.gaps || a.at - b.at || a.length - b.length)
    .map((row) => row.item);
}
