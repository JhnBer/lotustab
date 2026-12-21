import assert from "node:assert/strict";
import { test } from "node:test";
import { createDoubleShift } from "../../lib/doubleShift.ts";
import { matchParts, rank } from "./match.ts";

type Step = [type: "keydown" | "keyup", key: string, at: number, extra?: object];

function fires(steps: Step[]): boolean {
  const shift = createDoubleShift();
  return steps
    .map(([type, key, timeStamp, extra]) =>
      shift.onKey({ type, key, timeStamp, repeat: false, ctrlKey: false, altKey: false, metaKey: false, ...extra }),
    )
    .some(Boolean);
}

test("two quick Shift taps fire", () => {
  assert.equal(
    fires([["keydown", "Shift", 0], ["keyup", "Shift", 80], ["keydown", "Shift", 200], ["keyup", "Shift", 280]]),
    true,
  );
});

test("typing capitals, slow taps, held Shift and other modifiers do not fire", () => {
  const capital: Step[] = [["keydown", "Shift", 0], ["keydown", "A", 40], ["keyup", "A", 60], ["keyup", "Shift", 80]];
  assert.equal(fires([...capital, ["keydown", "Shift", 150], ["keyup", "Shift", 200]]), false);
  assert.equal(fires([["keydown", "Shift", 0], ["keyup", "Shift", 80], ["keydown", "a", 120], ["keyup", "a", 140], ["keydown", "Shift", 200], ["keyup", "Shift", 260]]), false);
  assert.equal(fires([["keydown", "Shift", 0], ["keyup", "Shift", 80], ["keydown", "Shift", 900], ["keyup", "Shift", 950]]), false);
  assert.equal(fires([["keydown", "Shift", 0], ["keyup", "Shift", 80], ["keydown", "Shift", 200], ["keyup", "Shift", 1200]]), false);
  assert.equal(fires([["keydown", "Shift", 0, { metaKey: true }], ["keyup", "Shift", 80], ["keydown", "Shift", 200], ["keyup", "Shift", 280]]), false);
});

test("a click between taps starts over", () => {
  const shift = createDoubleShift();
  const key = (type: string, timeStamp: number) =>
    shift.onKey({ type, key: "Shift", timeStamp, repeat: false, ctrlKey: false, altKey: false, metaKey: false });
  key("keydown", 0);
  key("keyup", 50);
  shift.reset();
  key("keydown", 100);
  assert.equal(key("keyup", 150), false);
});

const marked = (text: string, query: string) =>
  matchParts(text, query).map((part) => (part.match ? `[${part.text}]` : part.text)).join("");

test("fuzzy matches mark the letters that matched", () => {
  assert.equal(marked("tablepaw", "tablpw"), "[tabl]e[p]a[w]");
  assert.equal(marked("Import…", "OR"), "Imp[or]t…");
  assert.equal(marked("order_items", "order items"), "[order]_[items]");
  assert.equal(marked("a_x_abc_d", "abcd"), "a_x_[abc]_[d]");
  assert.equal(marked("users", "sru"), "users");
  assert.equal(marked("New query tab", "nw"), "[N]e[w] query tab");
  assert.equal(marked("New query tab", "nt"), "[N]ew query [t]ab");
  assert.equal(marked("users", "sr"), "users");
  assert.equal(marked("users", ""), "users");
});

test("exact pieces rank above gaps, then earlier and shorter first", () => {
  const names = ["old_reports", "vendors", "order_items", "users", "stores", "orders"];
  assert.deepEqual(rank(names, " OR ", (s) => s), ["orders", "order_items", "stores", "vendors", "old_reports"]);
  assert.deepEqual(rank(["o_r_d", "users", "record", "orders"], "ord", (s) => s), ["orders", "record", "o_r_d"]);
});
