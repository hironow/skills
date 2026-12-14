import { expect, test } from "bun:test";
import { Database } from "bun:sqlite";
import { label } from "./domain.js";
import { priorities } from "./repository.js";

test("labels follow shipment id order across the priority cutoff", () => {
  const db = new Database(":memory:");
  try {
    db.run("CREATE TABLE shipments (id INTEGER NOT NULL UNIQUE, units INTEGER NOT NULL)");
    expect(priorities(db)).toEqual([]);
    db.run("INSERT INTO shipments VALUES (3, 11), (1, 9), (2, 10)");
    expect(priorities(db)).toEqual(["standard", "priority", "priority"]);
  } finally {
    db.close();
  }
});

test("label keeps its numeric flag API", () => {
  expect([0, 1, 2].map(label)).toEqual(["standard", "priority", "standard"]);
});
