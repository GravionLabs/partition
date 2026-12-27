/** The styles of the pauses and of their dialogs; the gaps of the form are those of forms.md of Helix. */
export const pauseStyles = `
    :host {
      display: block;
      overflow-wrap: anywhere;
    }
    hx-field {
      display: block;
    }
    hx-message {
      display: block;
      margin-bottom: 0.5rem;
    }
    .pause {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: 0.5rem;
    }
    .pause p {
      margin: 0;
    }
    [role='status']:empty {
      margin: 0;
    }
    form {
      display: flex;
      flex-direction: column;
      gap: var(--h-space-4);
    }
    .kind {
      display: flex;
      align-items: flex-start;
      gap: var(--h-space-2);
      padding: var(--h-space-1) 0;
    }
    .kind input {
      flex: none;
    }
    .kind small {
      display: block;
      color: var(--h-text-muted-color);
    }
    input:not([type='radio']) {
      box-sizing: border-box;
      width: 100%;
    }
`;
