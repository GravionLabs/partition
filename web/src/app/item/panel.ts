import { inject, InjectionToken, signal } from "@angular/core";

export const panelKey = "partition.item.timeline-panel";
/** The least width of the panel, in px. */
export const narrowest = 320;
/** What the panel leaves to the diagram at least, in px. */
export const leftToDiagram = 400;
/** The width of the edge between them, the splitter, in px. */
export const edge = 8;

/** Whether the panel of the timeline is open, and how wide the person made it. */
export interface PanelChoice {
  open: boolean;
  width: number;
}

const firstChoice: PanelChoice = { open: false, width: 400 };

/** The widest the panel may be where diagram, edge and panel share `room` px; 0 is not measured yet. */
export function widest(room: number): number {
  return room
    ? Math.max(narrowest, room - leftToDiagram - edge)
    : Number.MAX_SAFE_INTEGER;
}

/** The width the panel has in that room, when the person asked for `width`. */
export function fitting(width: number, room: number): number {
  return Math.min(widest(room), Math.max(narrowest, width));
}

/** Where the choice is kept; undefined where the browser gives no storage. */
export const PANEL_STORAGE = new InjectionToken<
  Pick<Storage, "getItem" | "setItem"> | undefined
>("PANEL_STORAGE", {
  providedIn: "root",
  factory: () => {
    try {
      return window.localStorage;
    } catch {
      return undefined;
    }
  },
});

/** The choice kept in this browser, for every item; call it in an injection context. */
export function injectPanel() {
  const storage = inject(PANEL_STORAGE);
  const choice = signal(read(storage));
  return {
    choice: choice.asReadonly(),
    change: (part: Partial<PanelChoice>) => {
      choice.update((old) => ({ ...old, ...part }));
      try {
        storage?.setItem(panelKey, JSON.stringify(choice()));
      } catch {
        // A full or blocked storage: the choice holds until the page is left.
      }
    },
  };
}

function read(storage: Pick<Storage, "getItem"> | undefined): PanelChoice {
  try {
    const value = JSON.parse(storage?.getItem(panelKey) ?? "null") as
      | Partial<PanelChoice>
      | null;
    return typeof value?.open === "boolean" && Number.isFinite(value.width)
      ? { open: value.open, width: value.width! }
      : firstChoice;
  } catch {
    return firstChoice;
  }
}
