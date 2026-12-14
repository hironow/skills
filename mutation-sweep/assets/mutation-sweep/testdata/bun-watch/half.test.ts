import { test } from "bun:test";

const kept: Uint8Array[] = [];

test("keep 160 MiB for a while", async () => {
  kept.push(new Uint8Array(160 << 20).fill(1));
  await Bun.sleep(200);
});
