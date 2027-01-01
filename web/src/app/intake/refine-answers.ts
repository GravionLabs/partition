/** What a person answers the questions of a refine run with (docs/read.md). */

/** What was chosen or typed for a question: the number of an option, from 1, or a text. */
export interface Draft {
  option?: number;
  text?: string;
}

/** One answer of the body of POST /v1/refine-answers. */
export type Answer = { question: number; option: number } | { question: number; text: string };

/** The most answers one request takes. */
export const maxAnswers = 50;

/** The longest text of an answer. */
export const maxAnswerText = 2000;

/** The answer of a draft, null while nothing is chosen or typed. */
export function answerOf(question: number, draft: Draft | undefined): Answer | null {
  if (draft?.option) {
    return { question, option: draft.option };
  }
  const text = draft?.text?.trim();
  return text ? { question, text } : null;
}

export const sendLabel = (count: number): string =>
  `Send ${count} ${count === 1 ? 'answer' : 'answers'}`;

export const sentWords = (count: number): string =>
  `${count === 1 ? '1 answer was' : `${count} answers were`} sent. ` +
  'A session works the answers in about 2 minutes after the last one.';

/** What each refusal of POST /v1/refine-answers says. data/codes.spec.ts holds this to the Go code. */
export const answerRefusals: Record<string, string> = {
  no_right: 'You may not answer these questions.',
  account_not_linked: 'Your account is not linked to a user, so it may not answer.',
  no_github: 'This dispatcher has no GitHub App, so no answer can be sent.',
  no_run: 'There is no such refine run.',
  run_over: 'This refine run is closed or discarded.',
  question_not_open: 'A question is answered already or not open. Nothing was recorded.',
  no_more_answers: 'This run takes no more answers.',
};

export const unanswered =
  'No answer came, so it is not known whether the answers were recorded. What you typed stays.';

export const signedOut =
  'Your sign-in could not be renewed. Nothing was sent; what you typed stays, try again.';

/** A refusal or failure with the status and the code of the answer, in words. */
export function answerRefusedWords(status: number, error: string): string {
  if (Object.hasOwn(answerRefusals, error)) {
    return answerRefusals[error];
  }
  if (status >= 500) {
    return 'The dispatcher failed, so it is not known whether the answers were recorded.';
  }
  return `The dispatcher refused the change (status ${status}).`;
}
