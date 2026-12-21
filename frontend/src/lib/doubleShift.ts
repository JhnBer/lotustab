const TAP_MS = 300;

type Input = Pick<KeyboardEvent, "type" | "key" | "timeStamp" | "repeat" | "ctrlKey" | "altKey" | "metaKey">;

/** Reports the second of two quick, clean Shift taps. Any other key or a click in between starts over. */
export function createDoubleShift() {
  let downAt: number | null = null;
  let lastTap: number | null = null;

  function reset() {
    downAt = null;
    lastTap = null;
  }

  function onKey(event: Input): boolean {
    if (event.key !== "Shift" || event.ctrlKey || event.altKey || event.metaKey) {
      reset();
      return false;
    }
    if (event.type === "keydown") {
      if (event.repeat) {
        return false;
      }
      if (lastTap !== null && event.timeStamp - lastTap > TAP_MS) {
        lastTap = null;
      }
      downAt = event.timeStamp;
      return false;
    }
    if (downAt === null || event.timeStamp - downAt > TAP_MS) {
      reset();
      return false;
    }
    downAt = null;
    if (lastTap !== null) {
      lastTap = null;
      return true;
    }
    lastTap = event.timeStamp;
    return false;
  }

  return { onKey, reset };
}
