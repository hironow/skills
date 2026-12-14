import { writeFileSync } from "node:fs";

const phase = process.env.SWEEP_FIXTURE_PHASE!;
// How long to hold the allocation, in milliseconds; Infinity holds it until
// the run is stopped.
const hold = Number(process.env.SWEEP_FIXTURE_HOLD_MS!);
writeFileSync(phase, "entered");
const held = new Uint8Array(256 << 20).fill(1);
Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, hold);
writeFileSync(phase, String(held[0]));
// Exit before either the CLI preload or a test can start.
process.exit(0);
