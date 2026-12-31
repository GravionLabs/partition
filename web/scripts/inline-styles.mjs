// The CSS a TypeScript file holds: the `styles` of a component, the constants they name, and the
// `style` attributes of a template.

import ts from 'typescript';

const parse = (file, text) => ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);

const visit = (node, found) => {
  found(node);
  ts.forEachChild(node, (child) => visit(child, found));
};

const isProperty = (node, name) =>
  ts.isPropertyAssignment(node) && node.name.getText() === name;

/** The names of the constants that a `styles` of one of the files holds. */
export function styleNames(files) {
  const names = new Set();
  for (const { file, text } of files) {
    visit(parse(file, text), (node) => {
      if (!isProperty(node, 'styles')) return;
      visit(node.initializer, (inner) => {
        if (ts.isIdentifier(inner)) names.add(inner.text);
      });
    });
  }
  return names;
}

/**
 * The text of a TypeScript file with all but its styles blanked, so that a finding keeps its line
 * and column. `names` are those `styleNames` gives.
 */
export function inlineStyles(file, text, names) {
  const css = text.replace(/[^\n]/g, ' ').split('');
  /** Takes the text from `start` to `end`; the `;` behind it ends what is open there. */
  const take = (start, end) => {
    const part = text.slice(start, end).replace(/\$\{[^}]*\}/g, (s) => s.replace(/[^\n]/g, ' '));
    for (let i = 0; i < part.length; i++) css[start + i] = part[i];
    if (css[end] !== '\n') css[end] = ';';
  };
  const takeLiteral = (node) => {
    if (ts.isStringLiteralLike(node) || ts.isTemplateExpression(node)) {
      take(node.getStart() + 1, node.getEnd() - 1);
    } else {
      ts.forEachChild(node, takeLiteral);
    }
  };
  const takeAttributes = (node) => {
    const start = node.getStart();
    // `[style.x]` binds one value and is no CSS; `\sstyle=` leaves it out.
    for (const m of node.getText().matchAll(/\sstyle=(["'])(.*?)\1/gs)) {
      const from = start + m.index + m[0].indexOf(m[1]) + 1;
      take(from, from + m[2].length);
    }
  };
  visit(parse(file, text), (node) => {
    if (isProperty(node, 'styles')) {
      takeLiteral(node.initializer);
    } else if (isProperty(node, 'host')) {
      visit(node.initializer, (inner) => {
        if (isProperty(inner, "style") || isProperty(inner, "'style'")) takeLiteral(inner.initializer);
      });
    } else if (
      ts.isVariableDeclaration(node) &&
      node.initializer &&
      names.has(node.name.getText()) &&
      (ts.isStringLiteralLike(node.initializer) || ts.isTemplateExpression(node.initializer))
    ) {
      takeLiteral(node.initializer);
    } else if (isProperty(node, 'template')) {
      takeAttributes(node.initializer);
    }
  });
  return css.join('');
}
