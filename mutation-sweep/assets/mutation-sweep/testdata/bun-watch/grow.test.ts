import { test } from "bun:test";

const kept: Uint8Array[] = [];

test("grow to 320 MiB and stay", async () => {
  for (let i = 0; i < 320; i++) {
    kept.push(new Uint8Array(1 << 20).fill(1));
  }
  // Stay until the run is stopped. A run nothing stops ends at Bun's test
  // timeout, with no memory mark.
  await new Promise(() => {});
});
