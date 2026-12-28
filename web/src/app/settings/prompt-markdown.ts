import type { Provider } from '@angular/core';
import { LanguageDescription, LanguageSupport } from '@codemirror/language';
import { HX_CODE_LANGUAGES } from '@gravionlabs/helix-code';

/** The path that makes the editor and the difference show Markdown. */
export const markdownPath = 'prompt.md';

/** Markdown as the only language of the editor and the difference, loaded when one is shown. */
export const markdownOnly: Provider = {
  provide: HX_CODE_LANGUAGES,
  useValue: [
    LanguageDescription.of({
      name: 'Markdown',
      extensions: ['md'],
      // Without markdown() of the package, which brings the grammars of HTML, CSS and JavaScript.
      load: async () =>
        new LanguageSupport((await import('@codemirror/lang-markdown')).markdownLanguage),
    }),
  ],
};
