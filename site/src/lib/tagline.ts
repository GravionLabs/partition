/** The words of the tagline that lead to their page. */
const words = 'software factory';

/**
 * Makes "software factory" in the tagline of the rendered hero a link to its page, below `base`.
 * The hero of the theme prints the tagline as plain text, so the link is put in afterwards. It
 * throws, and so fails the build, when the hero has no tagline with these words.
 */
export function linkTagline(html: string, base: string): string {
  const tagline = /(<p class="tagline"[^>]*>)([\s\S]*?)(<\/p>)/;
  const [, open, text = '', close] = tagline.exec(html) ?? [];
  if (!text.includes(words)) throw new Error(`the hero has no tagline with "${words}"`);
  const link = `<a href="${base.replace(/\/$/, '')}/software-factory">${words}</a>`;
  return html.replace(tagline, () => `${open}${text.replace(words, link)}${close}`);
}
