import { getIndentation } from '@codemirror/language';
import { EditorState } from '@codemirror/state';
import { markdownLanguage } from './prompt-language';

describe('the Markdown of a prompt', () => {
  it('has the additions of GitHub', () => {
    const names = new Set<string>();
    markdownLanguage.parser
      .parse('# Work\n\n| a | b |\n| - | - |\n| c | d |\n\n- [ ] ~~old~~ `{repo}`\n')
      .iterate({ enter: (node) => void names.add(node.name) });

    for (const name of ['ATXHeading1', 'Table', 'TaskMarker', 'Strikethrough', 'InlineCode']) {
      expect(names).toContain(name);
    }
  });

  it('keeps the indent of the line before on a new line', () => {
    const text = '- one\n  two';
    const state = EditorState.create({ doc: text, extensions: [markdownLanguage] });

    expect(getIndentation(state, text.length)).toBeNull();
  });
});
