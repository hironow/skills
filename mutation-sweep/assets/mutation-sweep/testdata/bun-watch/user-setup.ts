// A project's own preload. It records whether the sweep's memory watcher
// had started when it ran.
(globalThis as Record<string, unknown>).userSetup =
  Symbol.for("mutation-sweep.memory-watcher") in globalThis ? "after the watcher" : "before the watcher";
