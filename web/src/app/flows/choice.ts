// What a person chose on the page of a flow, as its address holds it:
// `?step=<name>` or `?from=<name>&to=<name>`. Without imports of the page, so
// that the routes can read it before the code of the page is loaded.
import type { ParamMap, Params } from '@angular/router';

export type FlowChoice = { step: string } | { from: string; to: string };

/** The address parameters of a choice. */
export const choiceParams = ['step', 'from', 'to'];

/** Whether an address is that of the page of one flow. */
export const isFlowPage = (url: string) => /^\/flows\/[^/?#;]/.test(url);

export function readFlowChoice(query: ParamMap): FlowChoice | null {
  const step = query.get('step');
  if (step) {
    return { step };
  }
  const from = query.get('from');
  const to = query.get('to');
  return from && to ? { from, to } : null;
}

/** One text per choice, to compare choices and to find the row of one. */
export function choiceKey(choice: FlowChoice): string {
  return JSON.stringify('step' in choice ? [choice.step] : [choice.from, choice.to]);
}

/** The query of a link to a choice, or to the lists; merged into the address. */
export function choiceQuery(choice: FlowChoice | null): Params {
  return { step: null, from: null, to: null, ...choice };
}
