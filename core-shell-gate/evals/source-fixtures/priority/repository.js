import { label } from "./domain.js";

export function priorities(db) {
  const rows = db.query(
    "SELECT CASE WHEN units >= 10 THEN 1 ELSE 0 END AS priority FROM shipments ORDER BY id",
  ).all();
  return rows.map(row => label(row.priority));
}
