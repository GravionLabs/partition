/** The reason of a release that waits for a person, as a sentence without its commands. */
import type { ReadRelease } from '../data/read';

/** A clause that holds one of these is a command; the page Releases shows it. */
const command = /\b(partition release (approve|continue|stop)|git (fetch|push))\b/;
const pullRequest = /https:\/\/github\.com\/[\w.-]+\/[\w.-]+\/pull\/\d+/g;
const person = 'a person: ';

function sentence(text: string): string {
  const said = text.replace(pullRequest, 'the release pull request');
  const capital = said.charAt(0).toUpperCase() + said.slice(1);
  return /[.!?]$/.test(capital) ? capital : `${capital}.`;
}

/**
 * What the release waits for. The dispatcher says either what it waits for, or, after
 * "a person: ", what happened and then the commands, each clause after a semicolon.
 */
export function releaseLine({ step, waiting }: ReadRelease): string {
  if (!waiting) {
    return 'Waits for a person.';
  }
  if (!waiting.startsWith(person)) {
    return sentence(`Waits for ${waiting}`);
  }
  if (step === 'approval') {
    return 'The candidate waits for your approval.';
  }
  const clauses = waiting.slice(person.length).split('; ');
  const first = clauses.findIndex((c) => command.test(c));
  const told = (first < 0 ? clauses : clauses.slice(0, first)).join('; ');
  return told ? sentence(told) : 'Waits for a person.';
}
