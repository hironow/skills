import { expect, test } from "bun:test";

test("the project's preload still runs, before the watcher", async () => {
  expect((globalThis as Record<string, unknown>).userSetup).toBe("before the watcher");
  // long enough for the watcher, which starts in a Worker, to measure
  await Bun.sleep(100);
});
