/** The messages of a text/event-stream, in the form the dispatcher writes it. */
export class MessageParser {
  private rest = '';
  private data: string[] = [];

  /** The data of every message that `chunk` completes. */
  push(chunk: string): string[] {
    const lines = (this.rest + chunk).split('\n');
    this.rest = lines.pop() ?? '';
    const messages: string[] = [];
    for (const line of lines) {
      if (line === '') {
        if (this.data.length > 0) {
          messages.push(this.data.join('\n'));
          this.data = [];
        }
      } else if (line.startsWith('data:')) {
        this.data.push(line.slice(5).replace(/^ /, ''));
      }
      // Comments keep the connection open; the id is also in the data.
    }
    return messages;
  }
}
