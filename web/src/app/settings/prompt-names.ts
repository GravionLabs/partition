/** Where a name stands in a text: from its first character to behind its last. */
export interface Place {
  from: number;
  to: number;
}

/** What a stored text needs and this one lacks. */
export interface Lacking {
  placeholders: string[];
  /** Fields of the result, which a text names in quotes or backticks. */
  fields: string[];
}

/**
 * Every place of the given placeholders, in the order of the text. They are written with their
 * braces, such as `{repo}`; another name in braces is not found.
 */
export function placesOf(text: string, placeholders: readonly string[]): Place[] {
  const known = new Set(placeholders);
  return [...text.matchAll(/\{[a-z]+\}/g)]
    .filter(([name]) => known.has(name))
    .map(({ 0: name, index }) => ({ from: index, to: index + name.length }));
}

/** What the dispatcher would miss in a text (CheckPrompt of internal/flow). */
export function lacking(
  text: string,
  placeholders: readonly string[],
  fields: readonly string[] = [],
): Lacking {
  return {
    placeholders: placeholders.filter((name) => !text.includes(name)),
    fields: fields.filter((name) => !text.includes(`"${name}"`) && !text.includes('`' + name + '`')),
  };
}
