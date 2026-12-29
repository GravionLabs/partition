import {
  defineLanguageFacet,
  indentNodeProp,
  Language,
  languageDataProp,
} from '@codemirror/language';
import { Emoji, GFM, parser, Subscript, Superscript } from '@lezer/markdown';

const data = defineLanguageFacet({ commentTokens: { block: { open: '<!--', close: '-->' } } });

/**
 * Markdown with the additions of GitHub, as markdownLanguage of @codemirror/lang-markdown has it.
 * That package imports the grammars of HTML, CSS and JavaScript, whatever is taken from it.
 */
export const markdownLanguage = new Language(
  data,
  parser.configure([
    GFM,
    Subscript,
    Superscript,
    Emoji,
    {
      props: [
        // A new line keeps the indent of the one before.
        indentNodeProp.add({ Document: () => null }),
        languageDataProp.add({ Document: data }),
      ],
    },
  ]),
  [],
  'markdown',
);
